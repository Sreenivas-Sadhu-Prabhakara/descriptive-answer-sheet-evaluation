package marking

import (
	"fmt"
	"sort"
)

// MinQuestionsToJudge is how many final questions a topic needs before the
// tool will call it a weakness. One bad answer is one bad answer.
const MinQuestionsToJudge = 2

// WeakMargin10 is how far below the rest (in tenths of a percentage point) a
// topic must sit to be called a weakness: 5 points. A fixed choice of this tool,
// so a 0.6-point dip is not reported as a weak area.
const WeakMargin10 = 50

// Line is one topic or criterion in a student's analytics.
type Line struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Spellings    []string `json:"spellings"` // every way it was typed; more than one is a look-alike warning
	Scored       Marks    `json:"scored"`
	Max          Marks    `json:"max"`
	Percent10    int64    `json:"percent10"`
	Questions    int      `json:"questions"`    // final answers counted
	NotAttempted int      `json:"notAttempted"` // of those, how many were not attempted (counted as 0)
	Pending      int      `json:"pending"`      // answers not yet final, left out of the figures
	Cohort10     int64    `json:"cohort10"`     // the same topic across every student's final answers
	CohortN      int      `json:"cohortN"`
	Judgeable    bool     `json:"judgeable"`
	Weakest      bool     `json:"weakest"`
}

// Analytics is one student's topic-wise and criterion-wise picture.
type Analytics struct {
	StudentID string `json:"studentId"`
	Topics    []Line `json:"topics"`
	Criteria  []Line `json:"criteria"`
	Booklets  int    `json:"booklets"`
	Note      string `json:"note"`
}

type tally struct {
	label     string
	spellings map[string]bool
	scored    Marks
	max       Marks
	n, na, p  int
}

func (t *tally) add(raw string, o *Outcome, score *Score) {
	if t.spellings == nil {
		t.spellings = map[string]bool{}
	}
	t.spellings[raw] = true
	if t.label == "" {
		t.label = raw
	}
	if o == nil {
		t.p++
		return
	}
	t.n++
	if !o.Attempted {
		t.na++
	}
	if score != nil {
		t.scored += score.Awarded
		t.max += score.Max
		return
	}
	t.scored += o.Total
	t.max += o.Max
}

// StudentAnalytics works over every live booklet of the student, all tests.
// Only final answers are counted; the rest are reported as pending, never as 0.
func (r *Register) StudentAnalytics(studentID string) Analytics {
	mine := map[string]*tally{}
	cohort := map[string]*tally{}
	mineC := map[string]*tally{}
	cohortC := map[string]*tally{}
	get := func(m map[string]*tally, k string) *tally {
		if m[k] == nil {
			m[k] = &tally{}
		}
		return m[k]
	}
	out := Analytics{StudentID: studentID, Topics: []Line{}, Criteria: []Line{}}
	for i := range r.Booklets {
		b := &r.Booklets[i]
		if b.Withdrawn != "" {
			continue
		}
		t, _ := r.Test(b.TestID)
		own := b.StudentID == studentID
		if own {
			out.Booklets++
		}
		for j := range t.Questions {
			q := &t.Questions[j]
			a := r.Status(t, b, q)
			k := Key(q.Topic)
			get(cohort, k).add(q.Topic, a.Outcome, nil)
			if own {
				get(mine, k).add(q.Topic, a.Outcome, nil)
			}
			for _, c := range q.Criteria {
				var sc *Score
				if a.Outcome != nil {
					for x := range a.Outcome.Scores {
						if a.Outcome.Scores[x].CriterionID == c.ID {
							sc = &a.Outcome.Scores[x]
						}
					}
				}
				ck := Key(c.Name)
				get(cohortC, ck).add(c.Name, a.Outcome, sc)
				if own {
					get(mineC, ck).add(c.Name, a.Outcome, sc)
				}
			}
		}
	}
	out.Topics = lines(mine, cohort)
	out.Criteria = lines(mineC, cohortC)
	out.Note = fmt.Sprintf("A topic is called a weakness only with at least %d final answers in it, and only when its share is at least 5 percentage points below the student's other judgeable topics put together. Answers not yet final are left out and counted as pending; not-attempted answers count as 0 of their marks.", MinQuestionsToJudge)
	return out
}

func lines(mine, cohort map[string]*tally) []Line {
	out := []Line{}
	for k, t := range mine {
		l := Line{Key: k, Label: t.label, Scored: t.scored, Max: t.max, Questions: t.n, NotAttempted: t.na, Pending: t.p,
			Percent10: Percent10(t.scored, t.max), Judgeable: t.n >= MinQuestionsToJudge && t.max > 0}
		spell := t.spellings
		if c := cohort[k]; c != nil {
			spell = c.spellings // look-alikes typed on any test, not just this student's
		}
		for s := range spell {
			l.Spellings = append(l.Spellings, s)
		}
		sort.Strings(l.Spellings)
		l.Label = l.Spellings[0]
		if c := cohort[k]; c != nil {
			l.Cohort10, l.CohortN = Percent10(c.scored, c.max), c.n
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Judgeable != out[j].Judgeable {
			return out[i].Judgeable
		}
		if out[i].Percent10 != out[j].Percent10 {
			return out[i].Percent10 < out[j].Percent10
		}
		return out[i].Key < out[j].Key
	})
	// The lowest judgeable lines, up to three, each at least WeakMargin10 below
	// the share of the student's other judgeable lines put together. With only
	// one judgeable line there is nothing to compare it with.
	judgeable := 0
	var jScored, jMax Marks
	for _, l := range out {
		if l.Judgeable {
			judgeable++
			jScored += l.Scored
			jMax += l.Max
		}
	}
	marked := 0
	for i := range out {
		if judgeable < 2 || marked == 3 || !out[i].Judgeable {
			break
		}
		rest := Percent10(jScored-out[i].Scored, jMax-out[i].Max)
		if out[i].Percent10 <= rest-WeakMargin10 {
			out[i].Weakest = true
			marked++
		}
	}
	return out
}

// Task is one answer waiting for one evaluator.
type Task struct {
	BookletID  string `json:"bookletId"`
	QuestionID string `json:"questionId"`
	TestID     string `json:"testId"`
	TestCode   string `json:"testCode"`
	No         string `json:"no"`
	Roll       string `json:"roll"`
	Role       string `json:"role"`
	State      string `json:"state"`
	Why        string `json:"why"`
	Done       bool   `json:"done"` // already marked by this evaluator: open it to correct
}

// Queue lists what an evaluator has to do now, in every role they hold, then
// (Done) the answers they have already marked, which they may open to correct.
// An empty queue says nothing about the test as a whole: the Overview does that.
func (r *Register) Queue(evaluatorID string) []Task {
	out := []Task{}
	for i := range r.Booklets {
		b := &r.Booklets[i]
		if b.Withdrawn != "" {
			continue
		}
		t, _ := r.Test(b.TestID)
		for j := range t.Questions {
			q := &t.Questions[j]
			a := r.Status(t, b, q)
			add := func(role string, done bool) {
				out = append(out, Task{BookletID: b.ID, QuestionID: q.ID, TestID: t.ID, TestCode: t.Code, No: q.No,
					Roll: r.roll(b.StudentID), Role: role, State: a.State, Why: a.Why, Done: done})
			}
			firstStale := a.First != nil && !sameInts(a.First.Pages, a.Pages)
			secondStale := a.Second != nil && !sameInts(a.Second.Pages, a.Pages)
			switch {
			case q.Evaluator == evaluatorID && (a.First == nil || firstStale):
				add(RoleFirst, false)
			case q.Second == evaluatorID && a.First != nil && !firstStale && (a.Second == nil || secondStale):
				add(RoleSecond, false)
			}
			if t.Moderator == evaluatorID && a.State == StateNeedsModerat {
				add(RoleModerator, false)
			}
			// Answers this evaluator has a live marking on and owes nothing more: correctable.
			for _, e := range []*Entry{a.First, a.Second, a.Moderator} {
				if e == nil || e.EvaluatorID != evaluatorID {
					continue
				}
				pending := (e.Role == RoleFirst && firstStale) || (e.Role == RoleSecond && secondStale) || (e.Role == RoleModerator && a.State == StateNeedsModerat)
				assigned := map[string]string{RoleFirst: q.Evaluator, RoleSecond: q.Second, RoleModerator: t.Moderator}[e.Role]
				if !pending && assigned == evaluatorID {
					add(e.Role, true)
				}
			}
		}
	}
	return out
}

// Drift is how one evaluator's totals compare with their co-marker's on the
// answers both marked: positive is more generous, negative is stricter.
type Drift struct {
	EvaluatorID string `json:"evaluatorId"`
	Name        string `json:"name"`
	Pairs       int    `json:"pairs"`
	SumDiff     Marks  `json:"sumDiff"`  // own total minus the other's, summed
	MeanDiff    string `json:"meanDiff"` // exact to 0.001 mark
	OverTol     int    `json:"overTol"`  // pairs beyond tolerance
	Enough      bool   `json:"enough"`   // at least five pairs
}

// EvaluatorDrift compares evaluators on the double-marked answers of a test.
func (r *Register) EvaluatorDrift(testID string) []Drift {
	t, ok := r.Test(testID)
	if !ok {
		return []Drift{}
	}
	by := map[string]*Drift{}
	for i := range r.Booklets {
		b := &r.Booklets[i]
		if b.TestID != testID || b.Withdrawn != "" {
			continue
		}
		for j := range t.Questions {
			q := &t.Questions[j]
			a := r.Status(t, b, q)
			if a.First == nil || a.Second == nil {
				continue
			}
			over := int64(a.Gap)*100 > int64(q.Max())*int64(t.TolerancePct)
			for _, pair := range [][2]*Entry{{a.First, a.Second}, {a.Second, a.First}} {
				d := by[pair[0].EvaluatorID]
				if d == nil {
					ev, _ := r.Evaluator(pair[0].EvaluatorID)
					d = &Drift{EvaluatorID: ev.ID, Name: ev.Name}
					by[ev.ID] = d
				}
				d.Pairs++
				d.SumDiff += pair[0].Total() - pair[1].Total()
				if over {
					d.OverTol++
				}
			}
		}
	}
	out := []Drift{}
	for _, d := range by {
		d.Enough = d.Pairs >= 5
		d.MeanDiff = meanString(d.SumDiff, d.Pairs)
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// meanString writes sum/n marks rounded half away from zero to 0.001.
func meanString(sum Marks, n int) string {
	if n == 0 {
		return "—"
	}
	neg := sum < 0
	if neg {
		sum = -sum
	}
	v := (int64(sum)*20 + int64(n)) / (2 * int64(n)) // thousandths
	s := fmt.Sprintf("%d.%03d", v/1000, v%1000)
	if neg && v != 0 {
		s = "-" + s
	} else if v != 0 {
		s = "+" + s
	}
	return s
}
