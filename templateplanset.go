package xlsx

import (
	"fmt"
	"sort"
	"strings"
)

const (
	maxHiddenNames      = 65536
	maxHiddenNameNumber = int64(1000000000000000)
)

func quoteSheetName(name string) string {
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}

func refuseThreeD(location string) error {
	return templateError(TemplateUnsupportedFeature, fmt.Sprintf(
		"The %s has a 3-D reference (such as Sheet1:Sheet3!A1) that includes the sheet of an area. The library cannot move it when it adds rows. Fix: use one reference for each sheet.", location))
}

func threeDRule(sheets []templateSheetPlan, targetName string) func(first, last string) bool {
	order := make(map[string]int, len(sheets))
	for index := range sheets {
		order[sheetKey(sheets[index].name)] = index
	}
	targetKey := sheetKey(targetName)
	target := order[targetKey]
	return func(first, last string) bool {
		firstKey, lastKey := sheetKey(first), sheetKey(last)
		low, lowFound := order[firstKey]
		high, highFound := order[lastKey]
		if !lowFound || !highFound {
			return firstKey == targetKey || lastKey == targetKey
		}
		return target >= min(low, high) && target <= max(low, high)
	}
}

type hiddenNameDefinition struct {
	name      string
	reference string
}

type hiddenNames struct {
	known       map[string]string
	definitions []hiddenNameDefinition
	next        int64
}

func newHiddenNames(next int64) *hiddenNames {
	return &hiddenNames{known: map[string]string{}, next: next}
}

func (h *hiddenNames) nameFor(reference string) (string, error) {
	if known, found := h.known[reference]; found {
		return known, nil
	}
	if len(h.definitions) >= maxHiddenNames {
		return "", readError(CodeLimit, fmt.Sprintf("The template needs more than %d hidden names for formulas that refer to the rows of the areas", maxHiddenNames))
	}
	if h.next >= maxHiddenNameNumber {
		return "", readError(CodeLimit, fmt.Sprintf(
			"The template has a name _fill_<n> with a number so large that the library cannot make a new hidden name (the limit is %d)", maxHiddenNameNumber-1))
	}
	name := fmt.Sprintf("%s%d", fillNamePrefix, h.next)
	h.next++
	h.known[reference] = name
	h.definitions = append(h.definitions, hiddenNameDefinition{name: name, reference: reference})
	return name, nil
}

type planArea struct {
	sheetIndex int
	row        int
}

type sheetPlans struct {
	sheetIndex int
	areas      []int
	low        *rowInsertPlan
	high       *rowInsertPlan
}

type planSet struct {
	areas      []planArea
	sheets     []templateSheetPlan
	names      *hiddenNames
	extras     []int
	isSet      []bool
	sheetPlans []sheetPlans
	built      bool
	sheetOrder []int
	bySheet    map[int][]int
}

func newPlanSet(areas []planArea, sheets []templateSheetPlan, names *hiddenNames) *planSet {
	set := &planSet{
		areas: areas, sheets: sheets, names: names,
		extras: make([]int, len(areas)), isSet: make([]bool, len(areas)), bySheet: map[int][]int{},
	}
	for index, area := range areas {
		if _, exists := set.bySheet[area.sheetIndex]; !exists {
			set.sheetOrder = append(set.sheetOrder, area.sheetIndex)
		}
		set.bySheet[area.sheetIndex] = append(set.bySheet[area.sheetIndex], index)
	}
	sort.Ints(set.sheetOrder)
	return set
}

func (s *planSet) setExtra(area, extra int) {
	s.extras[area] = extra
	s.isSet[area] = true
	s.built = false
	s.sheetPlans = nil
}

func (s *planSet) isKnown(area int) bool {
	return s.isSet[area]
}

func (s *planSet) allKnown() bool {
	for _, known := range s.isSet {
		if !known {
			return false
		}
	}
	return true
}

func (s *planSet) offsetOf(area int) int {
	list := s.bySheet[s.areas[area].sheetIndex]
	offset := 0
	for index := 0; index < len(list) && list[index] < area; index++ {
		offset += s.extras[list[index]]
	}
	return offset
}

func (s *planSet) extraRowsOnSheet(sheetIndex int) int {
	total := 0
	for _, area := range s.bySheet[sheetIndex] {
		total += s.extras[area]
	}
	return total
}

func (s *planSet) planOf(sheetIndex int) (*rowInsertPlan, error) {
	entries, err := s.build()
	if err != nil {
		return nil, err
	}
	for index := range entries {
		if entries[index].sheetIndex == sheetIndex {
			return entries[index].low, nil
		}
	}
	return nil, nil
}

func (s *planSet) build() ([]sheetPlans, error) {
	if s.built {
		return s.sheetPlans, nil
	}
	entries := make([]sheetPlans, 0, len(s.sheetOrder))
	for _, sheetIndex := range s.sheetOrder {
		list := s.bySheet[sheetIndex]
		low := make([]insertPoint, len(list))
		high := make([]insertPoint, len(list))
		for index, area := range list {
			extra := s.extras[area]
			highExtra := extra
			if !s.isSet[area] {
				highExtra = 1
			}
			low[index] = insertPoint{row: s.areas[area].row, extra: extra}
			high[index] = insertPoint{row: s.areas[area].row, extra: highExtra}
		}
		name := s.sheets[sheetIndex].name
		rule := threeDRule(s.sheets, name)
		lowPlan, err := newRowInsertPlan(low, name)
		if err != nil {
			return nil, err
		}
		highPlan, err := newRowInsertPlan(high, name)
		if err != nil {
			return nil, err
		}
		lowPlan.threeDIncludesTarget = rule
		highPlan.threeDIncludesTarget = rule
		entries = append(entries, sheetPlans{sheetIndex: sheetIndex, areas: list, low: lowPlan, high: highPlan})
	}
	s.sheetPlans = entries
	s.built = true
	return entries, nil
}

type moveOptions struct {
	owner           int
	where           string
	whereText       func() string
	inside          int
	template        bool
	rule            bool
	singleCellGrows bool
}

func (s *planSet) move(text string, options moveOptions) (string, error) {
	if len(text) == 0 || len(s.bySheet) == 0 {
		return text, nil
	}
	entries, err := s.build()
	if err != nil {
		return "", err
	}
	unknown := !s.allKnown()
	result := text
	var compiled compiledFormula
	compiledReady := false
	for index := range entries {
		entry := &entries[index]
		ownerIsTarget := options.owner == entry.sheetIndex
		if !ownerIsTarget && strings.IndexByte(result, '!') < 0 {
			continue
		}
		insidePoint := -1
		if options.inside >= 0 && s.areas[options.inside].sheetIndex == entry.sheetIndex {
			for position, area := range entry.areas {
				if area == options.inside {
					insidePoint = position
					break
				}
			}
		}
		var namer *referenceNamer
		var namerFailure error
		if unknown {
			namer = s.namerFor(entry.high, options, &namerFailure)
		}
		plan := entry.low
		plan.threeDHit = false
		plan.formulaTooLong = false
		if !compiledReady || compiled.text != result {
			compiled = compileFormulaWithPrefixes(result)
			compiledReady = true
		}
		moved, moveErr := insertRows(compiled, plan, ownerIsTarget, insidePoint, namer, options.singleCellGrows)
		threeD := plan.threeDHit
		tooLong := plan.formulaTooLong
		plan.threeDHit = false
		plan.formulaTooLong = false
		if moveErr != nil {
			return "", moveErr
		}
		if namerFailure != nil {
			return "", namerFailure
		}
		if threeD {
			return "", refuseThreeD(options.at())
		}
		if tooLong {
			return "", readError(CodeLimit, fmt.Sprintf("The formula in %s is longer than %d characters after the rows moved", options.at(), maxFormulaChars))
		}
		result = moved
	}
	return result, nil
}

func (o moveOptions) at() string {
	if o.whereText != nil {
		return o.whereText()
	}
	return o.where
}

func (s *planSet) namerFor(high *rowInsertPlan, options moveOptions, failure *error) *referenceNamer {
	names := s.names
	ownerText := ""
	hasOwner := options.owner >= 0
	if hasOwner {
		ownerText = quoteSheetName(s.sheets[options.owner].name)
	}
	return &referenceNamer{
		high: high,
		name: func(sheetText string, hasSheet bool, absolute string, rowRelative, anyRelative bool) string {
			if *failure != nil {
				return ""
			}
			if options.rule && anyRelative {
				*failure = templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The %s has a relative reference to an area on a later sheet (%s). "+
						"Excel moves a relative reference of a rule or a validation for each cell of its range, but the library can write only one hidden name for it, because it writes the sheets in order and does not yet know the number of rows of that area. "+
						"Fix: use an absolute reference, for example %s, or put the area on an earlier sheet than the rule.",
					options.at(), strings.ReplaceAll(absolute, "$", ""), absolute))
				return ""
			}
			if options.template && rowRelative {
				*failure = templateError(TemplateUnsupportedFeature, fmt.Sprintf(
					"The %s is in the area row and has a relative reference to a row below the area (%s). "+
						"The library writes the new rows before it knows how many there are, so each new row would need its own hidden name. Fix: use an absolute reference, for example %s.",
					options.at(), strings.ReplaceAll(absolute, "$", ""), absolute))
				return ""
			}
			reference := absolute
			if hasSheet {
				reference = sheetText + "!" + absolute
			} else if hasOwner {
				reference = ownerText + "!" + absolute
			}
			name, err := names.nameFor(reference)
			if err != nil {
				*failure = err
				return ""
			}
			return name
		},
	}
}

type planMover struct {
	set *planSet
}

func (m planMover) move(text string, owner int, where string) (string, error) {
	return m.set.move(text, moveOptions{owner: owner, where: where, inside: -1})
}
