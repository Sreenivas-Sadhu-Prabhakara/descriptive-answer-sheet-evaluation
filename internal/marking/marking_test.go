package marking

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func ids() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("id%d", n) }
}

func m(s string) Marks {
	v, err := ParseMarks(s)
	if err != nil {
		panic(err)
	}
	return v
}

// fixture: one test, two questions (Q1 pages 1-2, 10 marks over two criteria,
// double-marked; Q2 page 3, 5 marks, single), two evaluators, a moderator, one
// student with a four-page booklet (page 4 is an extra sheet).
type fx struct {
	r              *Register
	t              Test
	q1, q2         Question
	e1, e2, mod    Evaluator
	stu            Student
	b              *Booklet
	newID          func() string
	content, intro string
}

func setup(t *testing.T, reconcile string) *fx {
	t.Helper()
	f := &fx{r: New(), newID: ids()}
	var err error
	f.e1, _ = f.r.PutEvaluator(Evaluator{Name: "Asha Rao"}, f.newID)
	f.e2, _ = f.r.PutEvaluator(Evaluator{Name: "Vikram Iyer"}, f.newID)
	f.mod, _ = f.r.PutEvaluator(Evaluator{Name: "Meera Nair"}, f.newID)
	f.stu, _ = f.r.PutStudent(Student{Roll: "R-101", Name: "Student One"}, f.newID)
	f.t, _, err = f.r.PutTest(Test{Code: "GS2-T1", Name: "GS2 mock 1", Step: 50, TolerancePct: 20, Reconcile: reconcile, Moderator: f.mod.ID,
		Questions: []Question{
			{No: "1", Topic: "Polity", FirstPage: 1, LastPage: 2, Evaluator: f.e1.ID, Second: f.e2.ID,
				Criteria: []Criterion{{Name: "Content", Max: m("6")}, {Name: "Structure", Max: m("4")}}},
			{No: "2", Topic: "polity ", FirstPage: 3, LastPage: 3, Evaluator: f.e1.ID,
				Criteria: []Criterion{{Name: "Content", Max: m("5")}}},
		}}, f.newID)
	if err != nil {
		t.Fatal(err)
	}
	f.q1, f.q2 = f.t.Questions[0], f.t.Questions[1]
	f.content, f.intro = f.q1.Criteria[0].ID, f.q1.Criteria[1].ID
	pages := []Page{{File: "1.jpg", Width: 1000, Height: 1400}, {File: "2.jpg", Width: 1000, Height: 1400}, {File: "3.jpg", Width: 1000, Height: 1400}}
	if err := f.r.AddBooklet(Booklet{ID: "b1", TestID: f.t.ID, StudentID: f.stu.ID, Pages: pages}); err != nil {
		t.Fatal(err)
	}
	f.b, _ = f.r.Booklet("b1")
	return f
}

func (f *fx) mark(t *testing.T, q Question, ev Evaluator, role string, scores map[string]Marks, sup int, reason string) Entry {
	t.Helper()
	e, err := f.r.Record(Submission{BookletID: "b1", QuestionID: q.ID, EvaluatorID: ev.ID, Role: role, Attempted: true,
		Scores: scores, Supersedes: sup, Reason: reason}, "2026-12-28T10:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (f *fx) status(q Question) Answer {
	tt, _ := f.r.Test(f.t.ID)
	qq, _ := tt.Question(q.ID)
	b, _ := f.r.Booklet("b1")
	return f.r.Status(tt, b, qq)
}

// ---------- marks arithmetic ----------

func TestParseAndFormatMarks(t *testing.T) {
	for in, want := range map[string]Marks{"7": 700, "7.5": 750, "7.25": 725, "0": 0, ".5": 50, " 12.50 ": 1250} {
		got, err := ParseMarks(in)
		if err != nil || got != want {
			t.Errorf("ParseMarks(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "-1", "7.125", "7.", "abc", "1e3", "100000"} {
		if _, err := ParseMarks(bad); err == nil {
			t.Errorf("ParseMarks(%q) accepted", bad)
		}
	}
	for v, want := range map[Marks]string{750: "7.5", 700: "7", 725: "7.25", 5: "0.05", 0: "0", -50: "-0.5"} {
		if v.String() != want {
			t.Errorf("%d.String() = %s, want %s", v, v.String(), want)
		}
	}
}

func TestRoundHalfUp(t *testing.T) {
	cases := []struct {
		num, den int64
		step     Marks
		want     Marks
	}{
		{1350, 2, 50, 700}, // (6.5+7)/2 = 6.75 → 7 in half marks
		{1300, 2, 50, 650}, // 6.5 exact
		{1325, 2, 50, 650}, // 6.625 → 6.5
		{1325, 2, 25, 675}, // 6.625 → 6.75 (half-up at quarters)
		{1350, 2, 100, 700},
		{50, 2, 100, 0}, // 0.25 → 0 in whole marks
		{100, 2, 100, 100},
	}
	for _, c := range cases {
		if got := RoundHalfUp(c.num, c.den, c.step); got != c.want {
			t.Errorf("RoundHalfUp(%d/%d, %d) = %d, want %d", c.num, c.den, c.step, got, c.want)
		}
	}
	if Percent10(2, 3) != 667 || Percent10(0, 0) != -1 || FormatPercent10(667) != "66.7%" {
		t.Error("Percent10 is off")
	}
	if halfOf(25) != "0.125" || halfOf(1350) != "6.75" || halfOf(200) != "1" {
		t.Errorf("halfOf: %s %s %s", halfOf(25), halfOf(1350), halfOf(200))
	}
}

// ---------- mislead 1: a page attributed to the wrong question ----------

func TestExtraSheetBlocksResultUntilAttributed(t *testing.T) {
	f := setup(t, ReconcileFirst)
	if err := f.r.AppendPages("b1", []Page{{File: "4.jpg", Width: 1000, Height: 1400}}); err != nil {
		t.Fatal(err)
	}
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 400}, 0, "")
	res := f.r.Result(f.b)
	if res.Complete || len(res.Unattributed) != 1 || res.Unattributed[0] != 4 {
		t.Fatalf("an unread extra sheet must block the result: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Problems, ";"), "pages [4]") {
		t.Errorf("problems do not name page 4: %v", res.Problems)
	}
	// Page 4 continues question 1: question 1's markings saw only pages 1-2 and are now stale.
	warn, err := f.r.SetPage("b1", 4, f.q1.ID)
	if err != nil || len(warn) != 1 || !strings.Contains(warn[0], "question 1") {
		t.Fatalf("moving a page into a marked answer must warn: %v %v", warn, err)
	}
	if a := f.status(f.q1); a.State != StateStale || a.Outcome != nil {
		t.Fatalf("a marking made without page 4 cannot stand: %+v", a)
	}
	var todo []Task
	for _, x := range f.r.Queue(f.e1.ID) {
		if !x.Done {
			todo = append(todo, x)
		}
	}
	if len(todo) != 1 || todo[0].QuestionID != f.q1.ID || todo[0].Role != RoleFirst {
		t.Fatalf("the first evaluator must get the stale answer back: %+v", todo)
	}
	e1, _ := f.r.Current("b1", f.q1.ID, RoleFirst)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 550, f.intro: 300}, e1.Seq, "read the extra sheet")
	if a := f.status(f.q1); a.State != StateStale {
		t.Fatalf("the second marking also saw only pages 1-2: %+v", a)
	}
	e2, _ := f.r.Current("b1", f.q1.ID, RoleSecond)
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 550, f.intro: 300}, e2.Seq, "read the extra sheet")
	res = f.r.Result(f.b)
	if !res.Complete || res.FinalTotal != 1250 {
		t.Fatalf("after re-marking with page 4: %+v", res)
	}
}

func TestRoughWorkPageIsAttributedNotLost(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.r.AppendPages("b1", []Page{{File: "4.jpg", Width: 10, Height: 10}})
	if _, err := f.r.SetPage("b1", 4, PageNone); err != nil {
		t.Fatal(err)
	}
	if u := Unattributed(&f.t, f.b); len(u) != 0 {
		t.Fatalf("a page set as rough work is attributed: %v", u)
	}
	if _, err := f.r.SetPage("b1", 4, "not-a-question"); err == nil {
		t.Fatal("an unknown question was accepted for a page")
	}
	if _, err := f.r.SetPage("b1", 9, PageNone); err == nil {
		t.Fatal("a page the booklet does not have was accepted")
	}
}

func TestTemplateChangeNamesMarkedAnswers(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 400}, 0, "")
	next := f.t
	next.Questions = append([]Question{}, f.t.Questions...)
	next.Questions[0].LastPage = 1
	next.Questions[1].FirstPage, next.Questions[1].LastPage = 2, 3
	_, warn, err := f.r.PutTest(next, f.newID)
	if err != nil {
		t.Fatal(err)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "question 2") {
		t.Fatalf("warnings = %v", warn)
	}
	if a := f.status(f.q2); a.State != StateStale {
		t.Fatalf("question 2 was marked on page 3 only; it is now pages 2-3: %+v", a)
	}
}

func TestOverlappingTemplateRefused(t *testing.T) {
	f := setup(t, ReconcileFirst)
	next := f.t
	next.Questions = append([]Question{}, f.t.Questions...)
	next.Questions[1].FirstPage = 2
	if _, _, err := f.r.PutTest(next, f.newID); err == nil || !strings.Contains(err.Error(), "share booklet pages") {
		t.Fatalf("overlap accepted: %v", err)
	}
}

// ---------- mislead 2: a part-marked script read as a low final score ----------

func TestUnmarkedIsNotZero(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 400}, 0, "")
	res := f.r.Result(f.b)
	if res.Complete {
		t.Fatal("question 1 is unmarked; the result cannot be complete")
	}
	if res.FinalTotal != 400 || res.Max != 1500 {
		t.Fatalf("total %d of %d", res.FinalTotal, res.Max)
	}
	if res.Answers[0].State != StateAwaitFirst || res.Answers[0].Outcome != nil {
		t.Fatalf("question 1: %+v", res.Answers[0])
	}
}

func TestNotAttemptedIsAnExplicitZero(t *testing.T) {
	f := setup(t, ReconcileFirst)
	_, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q2.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: false}, "x")
	if err != nil {
		t.Fatal(err)
	}
	a := f.status(f.q2)
	if a.State != StateFinal || a.Outcome.Attempted || a.Outcome.Total != 0 {
		t.Fatalf("%+v", a)
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: false,
		Scores: map[string]Marks{f.content: 100}}, "x"); err == nil {
		t.Fatal("not attempted with marks accepted")
	}
	// Attempted with a criterion left blank is refused: a blank is not a 0.
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{f.content: 100}}, "x"); err == nil || !strings.Contains(err.Error(), "Structure") {
		t.Fatalf("a blank criterion accepted: %v", err)
	}
}

func TestQuestionWithNobodyAssignedIsReported(t *testing.T) {
	f := setup(t, ReconcileFirst)
	next := f.t
	next.Questions = append([]Question{}, f.t.Questions...)
	next.Questions[1].Evaluator = ""
	f.r.PutTest(next, f.newID)
	res := f.r.Result(f.b)
	if res.Answers[1].State != StateNoEvaluator || !strings.Contains(strings.Join(res.Problems, ";"), "no first evaluator") {
		t.Fatalf("%+v", res)
	}
}

// ---------- mislead 3: marks outside the rubric, or a rubric changed under them ----------

func TestScoresValidatedAgainstRubric(t *testing.T) {
	f := setup(t, ReconcileFirst)
	try := func(sc map[string]Marks) error {
		_, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true, Scores: sc}, "x")
		return err
	}
	if err := try(map[string]Marks{f.content: 650, f.intro: 0}); err == nil {
		t.Error("6.5 out of 6 accepted")
	}
	if err := try(map[string]Marks{f.content: 525, f.intro: 0}); err == nil {
		t.Error("5.25 accepted in half-mark steps")
	}
	if err := try(map[string]Marks{f.content: 100, f.intro: 0, "other": 100}); err == nil {
		t.Error("a score for an unknown criterion accepted")
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e2.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{f.content: 100, f.intro: 0}}, "x"); err == nil {
		t.Error("an evaluator marked a role they are not assigned")
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e2.ID, Role: RoleSecond, Attempted: true,
		Scores: map[string]Marks{f.content: 100, f.intro: 0}}, "x"); err == nil {
		t.Error("a second marking before the first accepted")
	}
}

func TestRubricLockedOnceMarked(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	change := func(edit func(*Test)) error {
		next := f.t
		next.Questions = []Question{}
		for _, q := range f.t.Questions {
			q.Criteria = append([]Criterion{}, q.Criteria...)
			next.Questions = append(next.Questions, q)
		}
		edit(&next)
		_, _, err := f.r.PutTest(next, f.newID)
		return err
	}
	if err := change(func(t *Test) { t.Questions[0].Criteria[0].Max = m("8") }); err == nil {
		t.Error("a marked criterion's maximum changed")
	}
	if err := change(func(t *Test) {
		t.Questions[0].Criteria = append(t.Questions[0].Criteria, Criterion{Name: "Examples", Max: 100})
	}); err == nil {
		t.Error("a criterion added to a marked question")
	}
	if err := change(func(t *Test) { t.Questions = t.Questions[1:] }); err == nil {
		t.Error("a marked question removed")
	}
	if err := change(func(t *Test) { t.TolerancePct = 50 }); err == nil {
		t.Error("tolerance changed after marking began: a past discrepancy could be made to read clean")
	}
	if err := change(func(t *Test) { t.Reconcile = ReconcileMean }); err == nil {
		t.Error("reconciliation rule changed after marking began")
	}
	if err := change(func(t *Test) { t.Questions[0].Criteria[0].Name = "Content and depth" }); err != nil {
		t.Errorf("rewording a criterion should be allowed: %v", err)
	}
	// Question 2 is unmarked: its rubric may still change.
	if err := change(func(t *Test) { t.Questions[1].Criteria[0].Max = m("6") }); err != nil {
		t.Errorf("an unmarked question's rubric is still open: %v", err)
	}
	// The entry keeps its own snapshot of the rubric it was marked against.
	e, _ := f.r.Current("b1", f.q1.ID, RoleFirst)
	if e.Scores[0].Name != "Content" || e.Scores[0].Max != 600 {
		t.Errorf("snapshot lost: %+v", e.Scores[0])
	}
}

func TestForgedIDsCannotCollide(t *testing.T) {
	r, newID := New(), ids()
	tt, _, err := r.PutTest(Test{Code: "X", Name: "X", Step: 100, Reconcile: ReconcileFirst, Questions: []Question{
		{ID: "same", No: "1", Topic: "A", Criteria: []Criterion{{ID: "c", Name: "a", Max: 100}, {ID: "c", Name: "b", Max: 100}}},
		{ID: "same", No: "2", Topic: "A", Criteria: []Criterion{{Name: "a", Max: 100}}},
	}}, newID)
	if err != nil {
		t.Fatal(err)
	}
	if tt.Questions[0].ID == tt.Questions[1].ID || tt.Questions[0].Criteria[0].ID == tt.Questions[0].Criteria[1].ID || tt.Questions[0].ID == "same" {
		t.Fatalf("client IDs kept: %+v", tt.Questions)
	}
}

// ---------- mislead 4: moderation that hides a disagreement ----------

func TestDiscrepancyBeyondToleranceNeedsModerator(t *testing.T) {
	f := setup(t, ReconcileMean)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "") // 8
	if a := f.status(f.q1); a.State != StateAwaitSecond || a.Outcome != nil {
		t.Fatalf("a double-marked question with one marking is not final: %+v", a)
	}
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 350, f.intro: 200}, 0, "") // 5.5, gap 2.5 > 20% of 10
	a := f.status(f.q1)
	if a.State != StateNeedsModerat || a.Outcome != nil || a.Gap != 250 {
		t.Fatalf("a 2.5 gap on 10 marks at 20%% must go to the moderator, not be averaged: %+v", a)
	}
	if q := f.r.Queue(f.mod.ID); len(q) != 1 || q[0].Role != RoleModerator || q[0].Done {
		t.Fatalf("moderator queue: %+v", q)
	}
	if q := f.r.Queue(f.e2.ID); len(q) != 1 || !q[0].Done || q[0].Role != RoleSecond {
		t.Fatalf("the second evaluator's own marking must be listed as done, to correct: %+v", q)
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.mod.ID, Role: RoleModerator, Attempted: true,
		Scores: map[string]Marks{f.content: 450, f.intro: 250}}, "x"); err == nil {
		t.Fatal("a moderator decision without a reason accepted")
	}
	mod := f.mark(t, f.q1, f.mod, RoleModerator, map[string]Marks{f.content: 450, f.intro: 250}, 0, "second evaluator missed the federalism examples")
	a = f.status(f.q1)
	if a.State != StateFinal || a.Outcome.Total != 700 || a.Outcome.Basis != BasisModerated {
		t.Fatalf("%+v", a)
	}
	// The first evaluator re-marks after moderation: the moderator's old decision no longer stands.
	e1, _ := f.r.Current("b1", f.q1.ID, RoleFirst)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 600, f.intro: 400}, e1.Seq, "re-read")
	if a := f.status(f.q1); a.State != StateNeedsModerat || a.Outcome != nil {
		t.Fatalf("a stale moderation must not stand: %+v", a)
	}
	f.mark(t, f.q1, f.mod, RoleModerator, map[string]Marks{f.content: 500, f.intro: 300}, mod.Seq, "decided again on the new marking")
	if a := f.status(f.q1); a.State != StateFinal || a.Outcome.Total != 800 {
		t.Fatalf("%+v", a)
	}
}

func TestToleranceBoundaryIsExact(t *testing.T) {
	// gap exactly 20% of 10 = 2 is within; 2.5 is beyond (tested above).
	f := setup(t, ReconcileMean)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")  // 8
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 350, f.intro: 250}, 0, "") // 6
	a := f.status(f.q1)
	if a.State != StateFinal || a.Outcome.Basis != BasisAgreed {
		t.Fatalf("a gap equal to the tolerance is within it: %+v", a)
	}
	// mean per criterion: (5+3.5)/2 = 4.25 → 4.5; (3+2.5)/2 = 2.75 → 3; total 7.5 (unrounded mean 7)
	if a.Outcome.Total != 750 || a.Outcome.Scores[0].Awarded != 450 || a.Outcome.Scores[1].Awarded != 300 {
		t.Fatalf("mean outcome %+v", a.Outcome)
	}
	if !strings.Contains(a.Outcome.Note, "mean of 8 and 6 is 7") || !strings.Contains(a.Outcome.Note, "gives 7.5") {
		t.Errorf("the note must show rounding moved the mark: %s", a.Outcome.Note)
	}
}

func TestReconcileFirstKeepsFirstMarks(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 450, f.intro: 300}, 0, "")
	a := f.status(f.q1)
	if a.State != StateFinal || a.Outcome.Total != 800 || !strings.Contains(a.Outcome.Note, "second marking 7.5") {
		t.Fatalf("%+v", a.Outcome)
	}
}

func TestAttemptedDisagreementGoesToModerator(t *testing.T) {
	f := setup(t, ReconcileMean)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 50, f.intro: 0}, 0, "")
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e2.ID, Role: RoleSecond, Attempted: false}, "x"); err != nil {
		t.Fatal(err)
	}
	if a := f.status(f.q1); a.State != StateNeedsModerat {
		t.Fatalf("0.5 gap is in tolerance but attempted/not attempted is a disagreement: %+v", a)
	}
}

func TestEvaluatorDrift(t *testing.T) {
	f := setup(t, ReconcileMean)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 400, f.intro: 250}, 0, "")
	d := f.r.EvaluatorDrift(f.t.ID)
	if len(d) != 2 || d[0].Name != "Asha Rao" || d[0].MeanDiff != "+1.500" || d[1].MeanDiff != "-1.500" || d[0].Enough {
		t.Fatalf("%+v", d)
	}
}

// ---------- mislead 5: a mark silently overwritten ----------

func TestCorrectionSupersedesAndKeepsHistory(t *testing.T) {
	f := setup(t, ReconcileFirst)
	e := f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 400}, 0, "")
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q2.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{f.q2.Criteria[0].ID: 300}}, "x"); err == nil {
		t.Fatal("a second live first-marking accepted without naming the first")
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q2.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{f.q2.Criteria[0].ID: 300}, Supersedes: e.Seq}, "x"); err == nil {
		t.Fatal("a correction without a reason accepted")
	}
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 300}, e.Seq, "totalled wrongly")
	if a := f.status(f.q2); a.Outcome.Total != 300 {
		t.Fatalf("%+v", a.Outcome)
	}
	if h := f.r.History("b1", f.q2.ID); len(h) != 2 || h[0].Total() != 400 {
		t.Fatalf("the original must stay in the history: %+v", h)
	}
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q2.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{f.q2.Criteria[0].ID: 200}, Supersedes: e.Seq, Reason: "x"}, "x"); err == nil {
		t.Fatal("a correction of an already-superseded entry accepted (it would fork the history)")
	}
}

func TestReplayOrderDoesNotChangeResult(t *testing.T) {
	f := setup(t, ReconcileMean)
	e := f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 500, f.intro: 300}, 0, "")
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 400, f.intro: 250}, 0, "")
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 550, f.intro: 300}, e.Seq, "late correction")
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 450}, 0, "")
	want := f.r.Result(f.b)
	// q1: first 8.5 (corrected), second 6.5, gap 2 = tolerance, mean per criterion
	// (5.5+4)/2 = 4.75 → 5 and (3+2.5)/2 = 2.75 → 3, so 8; q2 4.5; total 12.5.
	if !want.Complete || want.Answers[0].Outcome.Total != 800 || want.FinalTotal != 1250 {
		t.Fatalf("in order: %+v", want)
	}
	rng := rand.New(rand.NewSource(7))
	for i := 0; i < 20; i++ {
		rng.Shuffle(len(f.r.Entries), func(a, b int) { f.r.Entries[a], f.r.Entries[b] = f.r.Entries[b], f.r.Entries[a] })
		got := f.r.Result(f.b)
		if got.FinalTotal != want.FinalTotal || got.Complete != want.Complete || got.Answers[0].State != want.Answers[0].State {
			t.Fatalf("shuffle %d changed the result: %+v vs %+v", i, got, want)
		}
	}
}

// ---------- mislead 6: analytics on thin or split data ----------

func TestAnalyticsMergesLookAlikesAndRefusesThinData(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: 300, f.intro: 200}, 0, "")
	f.mark(t, f.q1, f.e2, RoleSecond, map[string]Marks{f.content: 300, f.intro: 200}, 0, "")
	an := f.r.StudentAnalytics(f.stu.ID)
	if len(an.Topics) != 1 {
		t.Fatalf("'Polity' and 'polity ' are one topic: %+v", an.Topics)
	}
	p := an.Topics[0]
	if len(p.Spellings) != 2 || p.Questions != 1 || p.Pending != 1 || p.Judgeable || p.Weakest {
		t.Fatalf("one final answer cannot make a weakness, and the pending one is not a 0: %+v", p)
	}
	if p.Scored != 500 || p.Max != 1000 {
		t.Fatalf("only the final answer counts: %+v", p)
	}
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 100}, 0, "")
	an = f.r.StudentAnalytics(f.stu.ID)
	p = an.Topics[0]
	if !p.Judgeable || p.Scored != 600 || p.Max != 1500 || p.Percent10 != 400 {
		t.Fatalf("%+v", p)
	}
	// Criteria fold across questions: "Content" appears in both.
	var content *Line
	for i := range an.Criteria {
		if an.Criteria[i].Key == "content" {
			content = &an.Criteria[i]
		}
	}
	if content == nil || content.Scored != 400 || content.Max != 1100 || content.Questions != 2 {
		t.Fatalf("%+v", an.Criteria)
	}
}

func TestWeakestNeedsToBeBelowOwnLevel(t *testing.T) {
	r, newID := New(), ids()
	ev, _ := r.PutEvaluator(Evaluator{Name: "E"}, newID)
	st, _ := r.PutStudent(Student{Roll: "1"}, newID)
	tt, _, _ := r.PutTest(Test{Code: "T", Name: "T", Step: 100, Reconcile: ReconcileFirst, Questions: []Question{
		{No: "1", Topic: "Economy", FirstPage: 1, LastPage: 1, Evaluator: ev.ID, Criteria: []Criterion{{Name: "c", Max: 1000}}},
		{No: "2", Topic: "Economy", FirstPage: 2, LastPage: 2, Evaluator: ev.ID, Criteria: []Criterion{{Name: "c", Max: 1000}}},
		{No: "3", Topic: "Ethics", FirstPage: 3, LastPage: 3, Evaluator: ev.ID, Criteria: []Criterion{{Name: "c", Max: 1000}}},
		{No: "4", Topic: "Ethics", FirstPage: 4, LastPage: 4, Evaluator: ev.ID, Criteria: []Criterion{{Name: "c", Max: 1000}}},
	}}, newID)
	pg := Page{Width: 1, Height: 1}
	r.AddBooklet(Booklet{ID: "b", TestID: tt.ID, StudentID: st.ID, Pages: []Page{pg, pg, pg, pg}})
	for i, v := range []Marks{300, 500, 800, 800} {
		q := tt.Questions[i]
		if _, err := r.Record(Submission{BookletID: "b", QuestionID: q.ID, EvaluatorID: ev.ID, Role: RoleFirst, Attempted: true,
			Scores: map[string]Marks{q.Criteria[0].ID: v}}, "x"); err != nil {
			t.Fatal(err)
		}
	}
	an := r.StudentAnalytics(st.ID)
	if an.Topics[0].Label != "Economy" || !an.Topics[0].Weakest || an.Topics[1].Weakest {
		t.Fatalf("%+v", an.Topics)
	}
	// The browser run's case: one judgeable criterion 0.6 points under the overall
	// share is not a weakness, there is nothing else to compare it with.
	if c := an.Criteria; len(c) != 1 || c[0].Weakest {
		t.Fatalf("a lone criterion was called weak: %+v", c)
	}
}

func TestSmallDipIsNotAWeakness(t *testing.T) {
	r, newID := New(), ids()
	ev, _ := r.PutEvaluator(Evaluator{Name: "E"}, newID)
	st, _ := r.PutStudent(Student{Roll: "1"}, newID)
	qs := []Question{}
	for i, topic := range []string{"A", "A", "B", "B"} {
		qs = append(qs, Question{No: fmt.Sprint(i + 1), Topic: topic, FirstPage: i + 1, LastPage: i + 1, Evaluator: ev.ID, Criteria: []Criterion{{Name: "c", Max: 1000}}})
	}
	tt, _, _ := r.PutTest(Test{Code: "T", Name: "T", Step: 50, Reconcile: ReconcileFirst, Questions: qs}, newID)
	pg := Page{Width: 1, Height: 1}
	r.AddBooklet(Booklet{ID: "b", TestID: tt.ID, StudentID: st.ID, Pages: []Page{pg, pg, pg, pg}})
	// A: 7 + 7.5 = 72.5%; B: 7.5 + 7.5 = 75%. 2.5 points apart: not a weakness.
	for i, v := range []Marks{700, 750, 750, 750} {
		q := tt.Questions[i]
		r.Record(Submission{BookletID: "b", QuestionID: q.ID, EvaluatorID: ev.ID, Role: RoleFirst, Attempted: true, Scores: map[string]Marks{q.Criteria[0].ID: v}}, "x")
	}
	for _, l := range r.StudentAnalytics(st.ID).Topics {
		if l.Weakest {
			t.Fatalf("a 2.5-point dip was called a weakness: %+v", l)
		}
	}
}

// ---------- people and booklets ----------

func TestLookAlikeNamesRefused(t *testing.T) {
	r, newID := New(), ids()
	r.PutEvaluator(Evaluator{Name: "A. Rao"}, newID)
	if _, err := r.PutEvaluator(Evaluator{Name: "a rao"}, newID); err == nil {
		t.Error("'A. Rao' and 'a rao' became two evaluators")
	}
	r.PutStudent(Student{Roll: "R-101"}, newID)
	if _, err := r.PutStudent(Student{Roll: "r101"}, newID); err == nil {
		t.Error("'R-101' and 'r101' became two students")
	}
}

func TestOneLiveBookletPerStudentAndTest(t *testing.T) {
	f := setup(t, ReconcileFirst)
	err := f.r.AddBooklet(Booklet{ID: "b2", TestID: f.t.ID, StudentID: f.stu.ID, Pages: []Page{{Width: 1, Height: 1}}})
	if err == nil {
		t.Fatal("a second booklet for the same student and test accepted")
	}
	if err := f.r.Withdraw("b1", ""); err == nil {
		t.Fatal("a withdrawal without a reason accepted")
	}
	if err := f.r.Withdraw("b1", "wrong student's scan"); err != nil {
		t.Fatal(err)
	}
	if err := f.r.AddBooklet(Booklet{ID: "b2", TestID: f.t.ID, StudentID: f.stu.ID, Pages: []Page{{Width: 1, Height: 1}}}); err != nil {
		t.Fatal(err)
	}
	if len(f.r.TestResults(f.t.ID)) != 1 {
		t.Fatal("a withdrawn booklet is still counted")
	}
}

func TestAnnotationsValidated(t *testing.T) {
	f := setup(t, ReconcileFirst)
	sub := func(a Annotation) error {
		_, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q2.ID, EvaluatorID: f.e1.ID, Role: RoleFirst, Attempted: true,
			Scores: map[string]Marks{f.q2.Criteria[0].ID: 100}, Annotations: []Annotation{a}}, "x")
		return err
	}
	if sub(Annotation{Page: 1, X: 5, Y: 5, Kind: "tick"}) == nil {
		t.Error("an annotation on page 1 accepted for question 2 (page 3)")
	}
	if sub(Annotation{Page: 3, X: 5000, Y: 5, Kind: "tick"}) == nil {
		t.Error("an annotation off the page accepted")
	}
	if sub(Annotation{Page: 3, X: 5, Y: 5, Kind: "note"}) == nil {
		t.Error("an empty note accepted")
	}
	if sub(Annotation{Page: 3, X: 5, Y: 5, Kind: "smiley"}) == nil {
		t.Error("an unknown kind accepted")
	}
	if err := sub(Annotation{Page: 3, X: 500, Y: 700, Kind: "note", Text: " cite Art. 356 "}); err != nil {
		t.Fatal(err)
	}
}

func TestMarksCSVLeavesPendingBlank(t *testing.T) {
	f := setup(t, ReconcileFirst)
	f.r.PutStudent(Student{ID: f.stu.ID, Roll: "=R-101", Name: "Student One"}, f.newID)
	f.mark(t, f.q2, f.e1, RoleFirst, map[string]Marks{f.q2.Criteria[0].ID: 450}, 0, "")
	var b strings.Builder
	if err := f.r.WriteMarksCSV(&b, f.t.ID); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "'=R-101,Student One,1,Polity,awaiting-first,,,,10,") || !strings.Contains(lines[2], ",final,marked once,yes,4.5,5,4.5,,no") {
		t.Fatalf("%s", b.String())
	}
}

// The made-up worked example on the docs page, step by step.
func TestDocsWorkedExample(t *testing.T) {
	r, newID := New(), ids()
	e1, _ := r.PutEvaluator(Evaluator{Name: "Evaluator One"}, newID)
	e2, _ := r.PutEvaluator(Evaluator{Name: "Evaluator Two"}, newID)
	mod, _ := r.PutEvaluator(Evaluator{Name: "Moderator"}, newID)
	st, _ := r.PutStudent(Student{Roll: "R-101"}, newID)
	tt, _, err := r.PutTest(Test{Code: "GS2-M3", Name: "x", Step: 50, TolerancePct: 20, Reconcile: ReconcileMean, Moderator: mod.ID, Questions: []Question{
		{No: "1", Topic: "Polity", FirstPage: 1, LastPage: 2, Evaluator: e1.ID, Second: e2.ID,
			Criteria: []Criterion{{Name: "Introduction", Max: 200}, {Name: "Content", Max: 600}, {Name: "Conclusion", Max: 200}}},
		{No: "2", Topic: "polity", FirstPage: 3, LastPage: 3, Evaluator: e2.ID, Criteria: []Criterion{{Name: "Content", Max: 500}}},
	}}, newID)
	if err != nil {
		t.Fatal(err)
	}
	pg := Page{Width: 100, Height: 140}
	r.AddBooklet(Booklet{ID: "b", TestID: tt.ID, StudentID: st.ID, Pages: []Page{pg, pg, pg, pg}})
	q1, q2 := tt.Questions[0], tt.Questions[1]
	c := func(q Question, v ...Marks) map[string]Marks {
		out := map[string]Marks{}
		for i, x := range v {
			out[q.Criteria[i].ID] = x
		}
		return out
	}
	rec := func(q Question, ev Evaluator, role string, sc map[string]Marks, sup int, why string) Entry {
		e, err := r.Record(Submission{BookletID: "b", QuestionID: q.ID, EvaluatorID: ev.ID, Role: role, Attempted: true, Scores: sc, Supersedes: sup, Reason: why}, "x")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	first := rec(q1, e1, RoleFirst, c(q1, 150, 400, 100), 0, "")
	rec(q1, e2, RoleSecond, c(q1, 200, 450, 100), 0, "")
	rec(q2, e2, RoleFirst, c(q2, 350), 0, "")
	b, _ := r.Booklet("b")
	res := r.Result(b)
	if res.Complete || res.FinalTotal != 1100 || res.Answers[0].Outcome.Total != 750 {
		t.Fatalf("step 1-4, before page 4 is attributed: %+v", res)
	}
	if !strings.Contains(res.Answers[0].Outcome.Note, "mean of 6.5 and 7.5 is 7;") {
		t.Fatalf("note: %s", res.Answers[0].Outcome.Note)
	}
	r.SetPage("b", 4, PageNone)
	if res = r.Result(b); !res.Complete || res.FinalTotal != 1100 || res.Max != 1500 {
		t.Fatalf("step 4: %+v", res)
	}
	if p := r.StudentAnalytics(st.ID).Topics[0]; p.Percent10 != 733 || len(p.Spellings) != 2 {
		t.Fatalf("step 5: %+v", p)
	}
	rec(q1, e1, RoleFirst, c(q1, 50, 250, 50), first.Seq, "re-read")
	if res = r.Result(b); res.Complete || res.Answers[0].State != StateNeedsModerat {
		t.Fatalf("step 6, gap 4: %+v", res.Answers[0])
	}
	rec(q1, mod, RoleModerator, c(q1, 200, 350, 50), 0, "content is partial")
	if res = r.Result(b); !res.Complete || res.FinalTotal != 950 {
		t.Fatalf("step 6, moderated: %s", res.FinalTotal)
	}
}

// A page lost in the scanner shifts every later page under the wrong question,
// and the last question then has no page at all, so its evaluator is told to
// mark it "not attempted". A booklet shorter than the page template must never
// be stamped final.
func TestShortBookletIsNeverFinal(t *testing.T) {
	f := setup(t, ReconcileMean)
	two, _ := f.r.PutStudent(Student{Roll: "R-102"}, f.newID)
	pages := []Page{{File: "1.jpg", Width: 1000, Height: 1400}, {File: "3.jpg", Width: 1000, Height: 1400}}
	if err := f.r.AddBooklet(Booklet{ID: "b2", TestID: f.t.ID, StudentID: two.ID, Pages: pages}); err != nil {
		t.Fatal(err)
	}
	rec := func(q Question, ev Evaluator, role string, attempted bool, scores map[string]Marks) {
		t.Helper()
		if _, err := f.r.Record(Submission{BookletID: "b2", QuestionID: q.ID, EvaluatorID: ev.ID, Role: role, Attempted: attempted, Scores: scores}, "2026-12-28T10:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	rec(f.q1, f.e1, RoleFirst, true, map[string]Marks{f.content: m("4"), f.intro: m("3")})
	rec(f.q1, f.e2, RoleSecond, true, map[string]Marks{f.content: m("4"), f.intro: m("3")})
	rec(f.q2, f.e1, RoleFirst, false, nil) // no page belongs to Q2, so the evaluator can only say not attempted
	b, _ := f.r.Booklet("b2")
	res := f.r.Result(b)
	if res.Complete {
		t.Fatalf("a 2-page booklet on a 3-page template was stamped final: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Problems, " "), "page 3") {
		t.Fatalf("the problem must say the booklet stops short of the template: %v", res.Problems)
	}
}

// After evaluators are reassigned, one person must not end up as both the
// first and the second marker of an answer: the copy would call one person's
// two markings "double-marked, within tolerance".
func TestOneEvaluatorCannotHoldBothMarkings(t *testing.T) {
	f := setup(t, ReconcileMean)
	first := f.mark(t, f.q1, f.e1, RoleFirst, map[string]Marks{f.content: m("4"), f.intro: m("3")}, 0, "")
	swap := func() {
		t.Helper()
		tt, _ := f.r.Test(f.t.ID)
		next := *tt
		next.Questions = append([]Question{}, tt.Questions...)
		next.Questions[0].Evaluator, next.Questions[0].Second = f.e2.ID, f.e1.ID
		if _, _, err := f.r.PutTest(next, f.newID); err != nil {
			t.Fatal(err)
		}
	}
	swap()
	if _, err := f.r.Record(Submission{BookletID: "b1", QuestionID: f.q1.ID, EvaluatorID: f.e1.ID, Role: RoleSecond, Attempted: true,
		Scores: map[string]Marks{f.content: m("4.5"), f.intro: m("3")}}, "2026-12-28T11:00:00Z"); err == nil {
		t.Fatal("the first marker was allowed to second-mark the same answer")
	}
	// The other way round: the second marker takes over a first marking by correcting it.
	g := setup(t, ReconcileMean)
	first = g.mark(t, g.q1, g.e1, RoleFirst, map[string]Marks{g.content: m("4"), g.intro: m("3")}, 0, "")
	g.mark(t, g.q1, g.e2, RoleSecond, map[string]Marks{g.content: m("4"), g.intro: m("3")}, 0, "")
	f = g
	swap()
	if _, err := g.r.Record(Submission{BookletID: "b1", QuestionID: g.q1.ID, EvaluatorID: g.e2.ID, Role: RoleFirst, Attempted: true,
		Scores: map[string]Marks{g.content: m("5"), g.intro: m("3")}, Supersedes: first.Seq, Reason: "took over"}, "2026-12-28T11:00:00Z"); err == nil {
		t.Fatal("the second marker was allowed to replace the first marking of the same answer")
	}
}
