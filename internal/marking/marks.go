// Package marking is the evaluation workflow for handwritten descriptive answers:
// tests with per-question rubrics, scanned booklets split into questions by a page
// template, an append-only log of evaluator assessments, blind second marking,
// moderation of outliers, and topic-wise analytics. It has no I/O; the caller
// loads and saves the Register.
package marking

import (
	"fmt"
	"strconv"
	"strings"
)

// Marks are hundredths of a mark. 7.5 marks is 750. Marks are never held in a
// binary float, so a total of 250 half-marks is exactly 125, not 124.99999.
type Marks int64

// MaxMarksValue bounds any single mark figure: no question carries 10,000 marks.
const MaxMarksValue Marks = 999900

// ParseMarks reads "7", "7.5" or "7.25". It refuses negatives, more than two
// decimals and anything that is not a plain number.
func ParseMarks(s string) (Marks, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("a mark is empty")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (frac == "" || len(frac) > 2) {
		return 0, fmt.Errorf("%q: write marks with at most two decimals, like 7.5 or 7.25", s)
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%q is not a mark (digits and one decimal point only, no minus sign)", s)
		}
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > int64(MaxMarksValue/100) {
		return 0, fmt.Errorf("%q is too large to be a mark", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	m := Marks(w*100 + f)
	if m > MaxMarksValue {
		return 0, fmt.Errorf("%q is too large to be a mark", s)
	}
	return m, nil
}

// String writes the shortest exact form: 750 is "7.5", 700 is "7", 725 is "7.25".
func (m Marks) String() string {
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	whole, frac := int64(m)/100, int64(m)%100
	switch {
	case frac == 0:
		return fmt.Sprintf("%s%d", sign, whole)
	case frac%10 == 0:
		return fmt.Sprintf("%s%d.%d", sign, whole, frac/10)
	default:
		return fmt.Sprintf("%s%d.%02d", sign, whole, frac)
	}
}

// Steps a centre may mark in: quarter, half or whole marks.
var Steps = []Marks{25, 50, 100}

// ValidStep reports whether s is one of Steps.
func ValidStep(s Marks) bool {
	for _, v := range Steps {
		if v == s {
			return true
		}
	}
	return false
}

// RoundHalfUp rounds the exact fraction num/den (both non-negative, den > 0)
// to the nearest multiple of step, halves going up. It is used for the mean of
// two evaluators' marks: (6.5 + 7) / 2 = 6.75 rounds to 7 in half marks.
func RoundHalfUp(num, den int64, step Marks) Marks {
	d := den * int64(step)
	k := (2*num + d) / (2 * d)
	return Marks(k) * step
}

// Percent10 is scored/max as tenths of a percent, half up: 2/3 is 667 (66.7%).
// A zero max gives -1, which callers show as "no marks available".
func Percent10(scored, max Marks) int64 {
	if max <= 0 {
		return -1
	}
	return (2000*int64(scored) + int64(max)) / (2 * int64(max))
}

// FormatPercent10 writes 667 as "66.7%" and -1 as "—".
func FormatPercent10(p int64) string {
	if p < 0 {
		return "—"
	}
	return fmt.Sprintf("%d.%d%%", p/10, p%10)
}
