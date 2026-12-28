package marking

import (
	"encoding/csv"
	"io"
	"strings"
)

// WriteMarksCSV writes one row per answer of every live booklet of a test. A
// mark that is not final is left blank with its state beside it, never 0.
func (r *Register) WriteMarksCSV(w io.Writer, testID string) error {
	t, _ := r.Test(testID)
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"roll", "name", "question", "topic", "state", "basis", "attempted", "final_marks", "max_marks", "first_total", "second_total", "booklet_complete"}); err != nil {
		return err
	}
	for _, res := range r.TestResults(testID) {
		for i, a := range res.Answers {
			q := t.Questions[i]
			row := []string{safe(res.Roll), safe(res.Name), safe(q.No), safe(q.Topic), a.State, "", "", "", q.Max().String(), "", "", yes(res.Complete)}
			if a.Outcome != nil {
				row[5], row[6], row[7] = a.Outcome.Basis, yes(a.Outcome.Attempted), a.Outcome.Total.String()
			}
			if a.First != nil {
				row[9] = a.First.Total().String()
			}
			if a.Second != nil {
				row[10] = a.Second.Total().String()
			}
			if err := cw.Write(row); err != nil {
				return err
			}
		}
	}
	cw.Flush()
	return cw.Error()
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// safe stops a spreadsheet from running a typed value as a formula.
func safe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
