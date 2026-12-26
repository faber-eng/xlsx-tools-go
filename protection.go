package xlsx

import (
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"io"
	"strconv"
	"strings"
)

const (
	protectionSpinCount = 100000
	protectionSaltBytes = 16
)

type SheetProtection struct {
	Password                string
	AllowFormatCells        bool
	AllowFormatColumns      bool
	AllowFormatRows         bool
	AllowInsertColumns      bool
	AllowInsertRows         bool
	AllowInsertHyperlinks   bool
	AllowDeleteColumns      bool
	AllowDeleteRows         bool
	AllowSort               bool
	AllowAutoFilter         bool
	AllowPivotTables        bool
	AllowEditObjects        bool
	AllowEditScenarios      bool
	DenySelectLockedCells   bool
	DenySelectUnlockedCells bool
}

type protectionPlan struct {
	password string
	actions  string
}

type protectionAction struct {
	attribute       string
	allowed         bool
	allowedInSchema bool
}

func (p *SheetProtection) actionAttributes() string {
	actions := [...]protectionAction{
		{"objects", p.AllowEditObjects, true},
		{"scenarios", p.AllowEditScenarios, true},
		{"formatCells", p.AllowFormatCells, false},
		{"formatColumns", p.AllowFormatColumns, false},
		{"formatRows", p.AllowFormatRows, false},
		{"insertColumns", p.AllowInsertColumns, false},
		{"insertRows", p.AllowInsertRows, false},
		{"insertHyperlinks", p.AllowInsertHyperlinks, false},
		{"deleteColumns", p.AllowDeleteColumns, false},
		{"deleteRows", p.AllowDeleteRows, false},
		{"selectLockedCells", !p.DenySelectLockedCells, true},
		{"sort", p.AllowSort, false},
		{"autoFilter", p.AllowAutoFilter, false},
		{"pivotTables", p.AllowPivotTables, false},
		{"selectUnlockedCells", !p.DenySelectUnlockedCells, true},
	}
	var attributes strings.Builder
	for _, action := range actions {
		if action.allowed == action.allowedInSchema {
			continue
		}
		value := "1"
		if action.allowed {
			value = "0"
		}
		attributes.WriteString(" " + action.attribute + `="` + value + `"`)
	}
	return attributes.String()
}

func planProtection(protection *SheetProtection) (*protectionPlan, error) {
	if protection == nil {
		return nil, nil
	}
	if protection.Password != "" {
		if err := checkNamedPassword(protection.Password, "Protection.Password"); err != nil {
			return nil, err
		}
	}
	return &protectionPlan{password: strings.Clone(protection.Password), actions: protection.actionAttributes()}, nil
}

type protectionHashes struct {
	password   string
	attributes string
}

func (h *protectionHashes) of(password string, random io.Reader) (string, error) {
	if h.attributes != "" && password == h.password {
		return h.attributes, nil
	}
	if random == nil {
		random = rand.Reader
	}
	salt, err := randomBytes(random, protectionSaltBytes)
	if err != nil {
		return "", err
	}
	hash := sheetPasswordHash(password, salt)
	h.password = password
	h.attributes = `algorithmName="SHA-512" hashValue="` + base64.StdEncoding.EncodeToString(hash[:]) +
		`" saltValue="` + base64.StdEncoding.EncodeToString(salt) + `" spinCount="` + strconv.Itoa(protectionSpinCount) + `" `
	clear(hash[:])
	return h.attributes, nil
}

func sheetPasswordHash(password string, salt []byte) [sha512.Size]byte {
	units := passwordUnits(password)
	start := append(append(make([]byte, 0, len(salt)+len(units)), salt...), units...)
	clear(units)
	sum := sha512.Sum512(start)
	clear(start)
	var block [sha512.Size + 4]byte
	copy(block[:], sum[:])
	for round := range protectionSpinCount {
		binary.LittleEndian.PutUint32(block[sha512.Size:], uint32(round))
		sum = sha512.Sum512(block[:])
		copy(block[:], sum[:])
	}
	clear(block[:])
	return sum
}

func (p *protectionPlan) element(hashes *protectionHashes, random io.Reader) (string, error) {
	password := ""
	if p.password != "" {
		attributes, err := hashes.of(p.password, random)
		if err != nil {
			return "", err
		}
		password = attributes
	}
	return "<sheetProtection " + password + `sheet="1"` + p.actions + "/>", nil
}
