package main

import (
	"os"
	"regexp"
	"testing"
)

func TestFallbackVersionIsTheNewestRelease(t *testing.T) {
	changelog, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	newest := regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) \(\d{4}-`).FindSubmatch(changelog)
	if newest == nil {
		t.Fatal("the changelog has no released version")
	}
	if string(newest[1]) != fallbackVersion {
		t.Fatalf("fallbackVersion is %s, and the newest version in the changelog is %s", fallbackVersion, newest[1])
	}
}
