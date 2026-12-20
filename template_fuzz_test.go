package xlsx

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func checkMutantWithinBounds(t *testing.T, data []byte, seed templateSeed) mutantOutcome {
	t.Helper()
	started := processCPUTime()
	countFuzzExec()
	outcome, problem := exerciseTemplate(data, seed)
	elapsed := processCPUTime() - started
	tallyFuzzOutcome(outcome)
	if problem != nil {
		t.Fatalf("%s: %v", dumpMutant(t.Name(), data), problem)
	}
	if elapsed >= mutantCPULimit {
		t.Fatalf("%s: took %s of CPU time", dumpMutant(t.Name(), data), elapsed)
	}
	return outcome
}

func FuzzTemplateOpen(f *testing.F) {
	seeds := buildTemplateSeeds(f)
	for index, seed := range seeds {
		f.Add(seed.bytes(), uint8(index))
	}
	f.Fuzz(func(t *testing.T, data []byte, which uint8) {
		checkMutantWithinBounds(t, data, seeds[int(which)%len(seeds)])
	})
}

func FuzzTemplateSheetXML(f *testing.F) {
	seeds := buildTemplateSeeds(f)
	sheet := "xl/worksheets/sheet1.xml"
	for index, seed := range seeds {
		for _, entry := range seed.entries {
			if entry.name == sheet {
				f.Add(entry.data, uint8(index))
			}
		}
	}
	f.Fuzz(func(t *testing.T, xml []byte, which uint8) {
		seed := seeds[int(which)%len(seeds)]
		data := seed.withPart(sheet, func([]byte) []byte { return xml })
		checkMutantWithinBounds(t, data, seed)
	})
}

var definedNamesPattern = regexp.MustCompile(`(?s)<definedNames>.*?</definedNames>`)

func replaceDefinedNames(workbook []byte, inner []byte) []byte {
	replacement := "<definedNames>" + string(inner) + "</definedNames>"
	text := string(workbook)
	if definedNamesPattern.MatchString(text) {
		return []byte(definedNamesPattern.ReplaceAllLiteralString(text, replacement))
	}
	return []byte(strings.Replace(text, "</sheets>", "</sheets>"+replacement, 1))
}

func FuzzTemplateParts(f *testing.F) {
	seeds := buildTemplateSeeds(f)
	partNames := []string{"xl/workbook.xml", "xl/styles.xml", "xl/sharedStrings.xml", "definedNames"}
	for index, seed := range seeds {
		for partIndex, name := range partNames {
			for _, entry := range seed.entries {
				if name == "definedNames" && entry.name == "xl/workbook.xml" {
					match := definedNamesPattern.Find(entry.data)
					if match != nil {
						f.Add(match[len("<definedNames>"):len(match)-len("</definedNames>")], uint8(index), uint8(partIndex))
					}
				} else if entry.name == name {
					f.Add(entry.data, uint8(index), uint8(partIndex))
				}
			}
		}
	}
	f.Fuzz(func(t *testing.T, content []byte, which uint8, part uint8) {
		seed := seeds[int(which)%len(seeds)]
		name := partNames[int(part)%len(partNames)]
		var data []byte
		if name == "definedNames" {
			data = seed.withPart("xl/workbook.xml", func(workbook []byte) []byte { return replaceDefinedNames(workbook, content) })
		} else {
			data = seed.withPart(name, func([]byte) []byte { return content })
		}
		checkMutantWithinBounds(t, data, seed)
	})
}

func templateFuzzIterations(t *testing.T) int {
	value := os.Getenv("TEMPLATE_FUZZ_ITERATIONS")
	if value == "" {
		return 300
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 0 {
		t.Fatalf("TEMPLATE_FUZZ_ITERATIONS is %q", value)
	}
	return count
}

func TestTemplateMutants(t *testing.T) {
	skipUnderRace(t)
	iterations := templateFuzzIterations(t)
	seeds := buildTemplateSeeds(t)
	for _, seed := range seeds {
		outcome, problem := exerciseTemplate(seed.bytes(), seed)
		if problem != nil {
			t.Fatalf("seed %s: %v", seed.name, problem)
		}
		if !outcome.filled {
			t.Fatalf("seed %s must fill: %s", seed.name, outcome.failure)
		}
	}
	kinds, totalWeight := mutantKinds()
	rng := &fuzzPrng{state: 0x7e3917a1}
	baseline := fuzzLiveHeap()
	var peak uint64
	filled := 0
	failures := map[string]int{}
	kindCounts := map[string]int{}
	for iteration := 0; iteration < iterations; iteration++ {
		seed := pickOf(rng, seeds)
		made := mutateSeed(seed, kinds, totalWeight, rng)
		label := "mutant-" + strconv.Itoa(iteration) + "-" + seed.name + "-" + strings.Join(made.kinds, "+")
		for _, kind := range made.kinds {
			kindCounts[kind]++
		}
		started := processCPUTime()
		outcome, problem := exerciseTemplate(made.data, seed)
		elapsed := processCPUTime() - started
		if problem != nil {
			t.Fatalf("%s saved to %s: %v", label, dumpMutant(label, made.data), problem)
		}
		if elapsed >= mutantCPULimit {
			t.Fatalf("%s saved to %s: took %s of CPU time", label, dumpMutant(label, made.data), elapsed)
		}
		if outcome.filled {
			filled++
		} else {
			failures[outcome.failure]++
		}
		if iteration%mutantGCInterval != mutantGCInterval-1 {
			continue
		}
		live := fuzzLiveHeap()
		if live > baseline && uint64(live-baseline) > peak {
			peak = live - baseline
		}
		if live > baseline && live-baseline >= mutantHeapLimit {
			t.Fatalf("%s saved to %s: the live heap grew by %d MB after a garbage collection", label, dumpMutant(label, made.data), (live-baseline)>>20)
		}
	}
	t.Logf("filled %d of %d, peak heap growth %.1f MB", filled, iterations, float64(peak)/1048576)
	for _, kind := range fuzzSortedKeys(kindCounts) {
		t.Logf("kind %s: %d", kind, kindCounts[kind])
	}
	for _, failure := range fuzzSortedKeys(failures) {
		t.Logf("outcome %s: %d", failure, failures[failure])
	}
}

func TestTemplateSavedFuzzFailures(t *testing.T) {
	folder := filepath.Join("testdata", "template-fuzz")
	files, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	seeds := buildTemplateSeeds(t)
	byName := map[string]int{"simple": 0, "full-template-type": 2, "two-areas": 3, "wide": 4, "shared": 5, "table": 6}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".xlsx") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(folder, file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		seed := seeds[1]
		for name, index := range byName {
			if strings.Contains(file.Name(), "-"+name+"-") {
				seed = seeds[index]
			}
		}
		outcome, problem := exerciseTemplate(data, seed)
		if problem != nil {
			t.Errorf("%s: %v", file.Name(), problem)
		}
		if strings.HasPrefix(file.Name(), "badxml-") && (outcome.opened || outcome.failure != "*xlsx.ReadError BAD_XML") {
			t.Errorf("%s must give BAD_XML at open, got opened=%v failure=%q: %s", file.Name(), outcome.opened, outcome.failure, outcome.message)
		}
	}
}
