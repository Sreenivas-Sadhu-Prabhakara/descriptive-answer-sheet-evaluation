package main

import (
	"fmt"
	"html/template"
	"net/http"
	"os"

	"github.com/sreenivas-sadhu-prabhakara/descriptive-answer-sheet-evaluation/internal/marking"
)

var roleLabel = map[string]string{marking.RoleFirst: "Evaluator 1", marking.RoleSecond: "Evaluator 2", marking.RoleModerator: "Moderator"}

var glyph = map[string]string{"tick": "✓", "cross": "✗", "query": "?"}

var copyFuncs = template.FuncMap{
	"pct":  func(p int64) string { return marking.FormatPercent10(p) },
	"role": func(r string) string { return roleLabel[r] },
}

type copyMark struct {
	X, Y  int
	Kind  string
	Glyph string
	Num   int
	Role  string
}

type copyNote struct {
	Num        int
	Role, Text string
}

type copyPage struct {
	No, W, H int
	URL      string
	Missing  bool
	Font     int
	Marks    []copyMark
	Notes    []copyNote
}

type copyFeedback struct{ Who, Text string }

type copyQuestion struct {
	No, Topic, Prompt string
	Max               marking.Marks
	Answer            marking.Answer
	Feedback          []copyFeedback
	Pages             []copyPage
}

type copyView struct {
	Test      marking.Test
	Result    marking.BookletResult
	Questions []copyQuestion
	Rough     []int
	Analytics marking.Analytics
	Withdrawn string
	Generated string
}

// handleCopy renders the student's annotated copy: every answer's pages with
// the evaluators' marks drawn on them, the per-criterion marks, the feedback
// and the topic analytics. Until every answer is final it is stamped
// PROVISIONAL and says what is missing.
func (s *Server) handleCopy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("booklet")
	var view copyView
	found := false
	s.store.Read(func(reg *marking.Register) {
		b, ok := reg.Booklet(id)
		if !ok {
			return
		}
		found = true
		t, _ := reg.Test(b.TestID)
		view = copyView{Test: *t, Result: reg.Result(b), Analytics: reg.StudentAnalytics(b.StudentID), Withdrawn: b.Withdrawn, Generated: now()}
		for p := range b.Pages {
			if marking.Attribution(t, b, p+1) == marking.PageNone {
				view.Rough = append(view.Rough, p+1)
			}
		}
		for i, q := range t.Questions {
			a := view.Result.Answers[i]
			cq := copyQuestion{No: q.No, Topic: q.Topic, Prompt: q.Prompt, Max: q.Max(), Answer: a}
			entries := []*marking.Entry{a.First, a.Second, a.Moderator}
			for _, e := range entries {
				if e == nil {
					continue
				}
				text := e.Feedback
				if e.Role == marking.RoleModerator && e.Reason != "" {
					text = "Decision: " + e.Reason + nl(text)
				}
				if text != "" {
					cq.Feedback = append(cq.Feedback, copyFeedback{Who: roleLabel[e.Role], Text: text})
				}
			}
			num := 0
			for _, p := range a.Pages {
				pg := b.Pages[p-1]
				cp := copyPage{No: p, W: pg.Width, H: pg.Height, URL: fmt.Sprintf("/scan/%s/%d", b.ID, p), Font: max(pg.Width/22, 12)}
				if path, ok := s.scanPath(b.ID, p); !ok || !exists(path) {
					cp.Missing = true
				}
				for _, e := range entries {
					if e == nil {
						continue
					}
					for _, an := range e.Annotations {
						if an.Page != p {
							continue
						}
						mk := copyMark{X: an.X, Y: an.Y, Kind: an.Kind, Glyph: glyph[an.Kind], Role: e.Role}
						if an.Text != "" {
							num++
							mk.Num = num
							cp.Notes = append(cp.Notes, copyNote{Num: num, Role: roleLabel[e.Role], Text: an.Text})
						}
						cp.Marks = append(cp.Marks, mk)
					}
				}
				cq.Pages = append(cq.Pages, cp)
			}
			view.Questions = append(view.Questions, cq)
		}
	})
	if !found {
		http.Error(w, "no such booklet", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.copy.Execute(w, view); err != nil {
		http.Error(w, "could not render the copy", http.StatusInternalServerError)
	}
}

func nl(s string) string {
	if s == "" {
		return ""
	}
	return "\n" + s
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
