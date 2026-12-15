package main

import (
	"fmt"
	"math"
	"runtime/debug"
	"strings"
)

var headerNames = []string{"ID", "Name", "Email", "Amount", "Status"}

const amountFormat = "#,##0.00"

func rowName(index int) string {
	return fmt.Sprintf("Customer %d", index)
}

func rowEmail(index int) string {
	return fmt.Sprintf("customer%d@example.com", index)
}

func rowAmount(index int) float64 {
	return math.Mod(float64(index)*13.37, 10000)
}

func rowStatus(index int) string {
	if index%2 == 0 {
		return "paid"
	}
	return "open"
}

func moduleVersion(path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dependency := range info.Deps {
		if strings.EqualFold(dependency.Path, path) {
			return dependency.Version
		}
	}
	return "unknown"
}
