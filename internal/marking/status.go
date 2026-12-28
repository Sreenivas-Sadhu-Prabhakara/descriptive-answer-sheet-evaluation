package marking

import "fmt"

// States an answer (one question in one booklet) can be in. Only StateFinal
// carries a mark that counts; every other state counts as "not yet", never 0.
const (
	StateNoEvaluator  = "no-evaluator"     // nobody is assigned to mark it
	StateAwaitFirst   = "awaiting-first"   // assigned, not marked
	StateAwaitSecond  = "awaiting-second"  // double-marked question, second marking missing
	StateStale        = "stale"            // marked, but its pages changed since: mark again
	StateNeedsModerat = "needs-moderation" // two markings disagree beyond tolerance
	StateFinal        = "final"
)

// Bases of a final mark, printed beside it so nobody reads a single marking as
// a moderated one.
const (
	BasisSingle    = "marked once"
	BasisAgreed    = "double-marked, within tolerance"
	BasisModerated = "moderated"
)

// Outcome is the mark that counts for an answer.
type Outcome struct {
	Attempted bool    `json:"attempted"`
	Scores    []Score `json:"scores"`
	Total     Marks   `json:"total"`
	Max       Marks   `json:"max"`
	Basis     string  `json:"basis"`
	Note      string  `json:"note"`
}

// Answer is the derived state of one question in one booklet.
type Answer struct {
	BookletID  string   `json:"bookletId"`
	QuestionID string   `json:"questionId"`
	No         string   `json:"no"`
	State      string   `json:"state"`
	Why        string   `json:"why"`
	Pages      []int    `json:"pages"`
	First      *Entry   `json:"first"`
	Second     *Entry   `json:"second"`
	Moderator  *Entry   `json:"moderator"`
	Gap        Marks    `json:"gap"`       // |first − second| totals, when both exist
	Tolerance  string   `json:"tolerance"` // e.g. "2 marks (20% of 10)"
	Outcome    *Outcome `json:"outcome"`
}

// Status derives an answer's state from the log. Nothing here is stored.
func (r *Register) Status(t *Test, b *Booklet, q *Question) Answer {
	a := Answer{BookletID: b.ID, QuestionID: q.ID, No: q.No, Pages: PagesFor(t, b, q.ID)}
	a.Tolerance = fmt.Sprintf("more than %s%% of %s marks", fmt.Sprint(t.TolerancePct), q.Max())
	if e, ok := r.Current(b.ID, q.ID, RoleFirst); ok {
		a.First = &e
	}
	if e, ok := r.Current(b.ID, q.ID, RoleSecond); ok {
		a.Second = &e
	}
	if e, ok := r.Current(b.ID, q.ID, RoleModerator); ok {
		a.Moderator = &e
	}

	if a.First == nil {
		if q.Evaluator == "" {
			a.State, a.Why = StateNoEvaluator, "no first evaluator is assigned to this question"
		} else {
			a.State, a.Why = StateAwaitFirst, "not marked yet"
		}
		return a
	}
	if !sameInts(a.First.Pages, a.Pages) {
		a.State, a.Why = StateStale, fmt.Sprintf("first marking saw pages %v; the answer is now pages %v", a.First.Pages, a.Pages)
		return a
	}
	double := q.Second != "" || a.Second != nil
	if double {
		if a.Second == nil {
			a.State, a.Why = StateAwaitSecond, "the second, blind marking is not done"
			return a
		}
		if !sameInts(a.Second.Pages, a.Pages) {
			a.State, a.Why = StateStale, fmt.Sprintf("second marking saw pages %v; the answer is now pages %v", a.Second.Pages, a.Pages)
			return a
		}
		a.Gap = a.First.Total() - a.Second.Total()
		if a.Gap < 0 {
			a.Gap = -a.Gap
		}
	}

	if a.Moderator != nil {
		saw := []int{a.First.Seq}
		if a.Second != nil {
			saw = append(saw, a.Second.Seq)
		}
		if sameInts(a.Moderator.Saw, saw) && sameInts(a.Moderator.Pages, a.Pages) {
			a.State = StateFinal
			a.Outcome = outcomeOf(*a.Moderator, BasisModerated, "moderator: "+a.Moderator.Reason)
			return a
		}
		a.State, a.Why = StateNeedsModerat, "the answer was re-marked or re-paged after the moderator decided; the moderator must decide again"
		return a
	}

	if !double {
		a.State = StateFinal
		a.Outcome = outcomeOf(*a.First, BasisSingle, "")
		return a
	}
	if a.First.Attempted != a.Second.Attempted {
		a.State, a.Why = StateNeedsModerat, "one evaluator marked it attempted and the other did not"
		return a
	}
	// gap/max > pct/100, compared in integers so 20% of 7.5 is never rounded.
	if int64(a.Gap)*100 > int64(q.Max())*int64(t.TolerancePct) {
		a.State, a.Why = StateNeedsModerat, fmt.Sprintf("the two totals (%s and %s) differ by %s, %s", a.First.Total(), a.Second.Total(), a.Gap, a.Tolerance)
		return a
	}
	a.State = StateFinal
	if t.Reconcile == ReconcileFirst {
		a.Outcome = outcomeOf(*a.First, BasisAgreed, fmt.Sprintf("second marking %s, first marking %s stands", a.Second.Total(), a.First.Total()))
		return a
	}
	a.Outcome = meanOutcome(*a.First, *a.Second, t.Step)
	return a
}

func outcomeOf(e Entry, basis, note string) *Outcome {
	o := &Outcome{Attempted: e.Attempted, Scores: append([]Score{}, e.Scores...), Basis: basis, Note: note}
	for _, s := range e.Scores {
		o.Total += s.Awarded
		o.Max += s.Max
	}
	return o
}

// meanOutcome averages each criterion and rounds it half-up to the step. The
// unrounded mean of the totals is kept in the note, so a reader can see when
// rounding moved the mark.
func meanOutcome(a, b Entry, step Marks) *Outcome {
	o := &Outcome{Attempted: a.Attempted, Basis: BasisAgreed, Scores: []Score{}}
	other := map[string]Marks{}
	for _, s := range b.Scores {
		other[s.CriterionID] = s.Awarded
	}
	for _, s := range a.Scores {
		v := RoundHalfUp(int64(s.Awarded+other[s.CriterionID]), 2, step)
		o.Scores = append(o.Scores, Score{CriterionID: s.CriterionID, Name: s.Name, Max: s.Max, Awarded: v})
		o.Total += v
		o.Max += s.Max
	}
	o.Note = fmt.Sprintf("mean of %s and %s is %s; each criterion rounded half-up to %s gives %s", a.Total(), b.Total(), halfOf(a.Total()+b.Total()), step, o.Total)
	return o
}

// BookletResult is one booklet's whole result.
type BookletResult struct {
	BookletID    string   `json:"bookletId"`
	TestID       string   `json:"testId"`
	StudentID    string   `json:"studentId"`
	Roll         string   `json:"roll"`
	Name         string   `json:"name"`
	Answers      []Answer `json:"answers"`
	Unattributed []int    `json:"unattributed"`
	FinalTotal   Marks    `json:"finalTotal"` // sum of final answers only
	Max          Marks    `json:"max"`        // the whole paper
	Complete     bool     `json:"complete"`
	Problems     []string `json:"problems"`
}

// Result builds a booklet's result. FinalTotal adds up final answers only; when
// anything is not final the result is not Complete and Problems says why, so a
// part-marked script is never shown as a low score.
func (r *Register) Result(b *Booklet) BookletResult {
	t, _ := r.Test(b.TestID)
	s, _ := r.Student(b.StudentID)
	res := BookletResult{BookletID: b.ID, TestID: t.ID, StudentID: s.ID, Roll: s.Roll, Name: s.Name,
		Answers: []Answer{}, Problems: []string{}, Unattributed: Unattributed(t, b)}
	pending := 0
	for i := range t.Questions {
		q := &t.Questions[i]
		a := r.Status(t, b, q)
		res.Answers = append(res.Answers, a)
		res.Max += q.Max()
		if a.Outcome != nil {
			res.FinalTotal += a.Outcome.Total
		} else {
			pending++
			res.Problems = append(res.Problems, fmt.Sprintf("question %s: %s", q.No, a.Why))
		}
	}
	if len(res.Unattributed) > 0 {
		res.Problems = append(res.Problems, fmt.Sprintf("pages %v belong to no question: say which question they answer, or mark them rough work", res.Unattributed))
	}
	end := 0 // the last page the template expects
	for _, q := range t.Questions {
		end = max(end, q.LastPage)
	}
	if len(b.Pages) < end {
		res.Problems = append(res.Problems, fmt.Sprintf("the booklet has %d pages but the page template runs to page %d: a page may be missing, and one missing in the middle puts every later page under the wrong question; add the missing pages, or withdraw the booklet and upload it again in full", len(b.Pages), end))
	}
	if len(t.Questions) == 0 {
		res.Problems = append(res.Problems, "the test has no questions")
	}
	if b.Withdrawn != "" {
		res.Problems = append(res.Problems, "withdrawn: "+b.Withdrawn)
	}
	res.Complete = pending == 0 && len(res.Unattributed) == 0 && len(b.Pages) >= end && len(t.Questions) > 0 && b.Withdrawn == ""
	return res
}

// TestResults is every live booklet's result for a test, by roll number.
func (r *Register) TestResults(testID string) []BookletResult {
	out := []BookletResult{}
	for i := range r.Booklets {
		b := &r.Booklets[i]
		if b.TestID == testID && b.Withdrawn == "" {
			out = append(out, r.Result(b))
		}
	}
	sortByRoll(out)
	return out
}

func sortByRoll(rs []BookletResult) {
	for i := 1; i < len(rs); i++ {
		for j := i; j > 0 && Key(rs[j].Roll) < Key(rs[j-1].Roll); j-- {
			rs[j], rs[j-1] = rs[j-1], rs[j]
		}
	}
}

// halfOf writes m/2 exactly: half of 0.25 is "0.125", never a rounded figure.
func halfOf(m Marks) string {
	v := int64(m) * 5 // thousandths
	whole, frac := v/1000, v%1000
	if frac == 0 {
		return fmt.Sprint(whole)
	}
	f := fmt.Sprintf("%03d", frac)
	for f[len(f)-1] == '0' {
		f = f[:len(f)-1]
	}
	return fmt.Sprintf("%d.%s", whole, f)
}
