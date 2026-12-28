package marking

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Reconciliation rules for a double-marked answer whose two totals agree within
// tolerance. Both are the centre's own policy; neither is prescribed anywhere.
const (
	ReconcileFirst = "first" // the first evaluator's marks stand; the second is a check
	ReconcileMean  = "mean"  // each criterion is the mean of the two, rounded half-up to the step
)

// Roles an assessment can be made in.
const (
	RoleFirst     = "first"
	RoleSecond    = "second"
	RoleModerator = "moderator"
)

// Page attribution values beyond a question ID.
const (
	PageTemplate = ""     // follow the test's page template
	PageNone     = "none" // rough work, blank or cover page: deliberately not marked
)

// Annotation kinds an evaluator can place on a page.
var AnnotationKinds = []string{"tick", "cross", "query", "note"}

type Criterion struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Guidance string `json:"guidance"`
	Max      Marks  `json:"max"`
}

type Question struct {
	ID          string      `json:"id"`
	No          string      `json:"no"`
	Prompt      string      `json:"prompt"`
	Topic       string      `json:"topic"`
	ModelAnswer string      `json:"modelAnswer"`
	Criteria    []Criterion `json:"criteria"`
	FirstPage   int         `json:"firstPage"` // booklet page numbers, 1-based; 0 and 0 means no template pages
	LastPage    int         `json:"lastPage"`
	Evaluator   string      `json:"evaluator"` // first evaluator's ID; "" = not yet assigned
	Second      string      `json:"second"`    // second evaluator's ID; "" = marked once
}

// Max is the sum of the criteria maxima.
func (q Question) Max() Marks {
	var t Marks
	for _, c := range q.Criteria {
		t += c.Max
	}
	return t
}

type Test struct {
	ID           string     `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	Date         string     `json:"date"`
	Step         Marks      `json:"step"`
	TolerancePct int        `json:"tolerancePct"`
	Reconcile    string     `json:"reconcile"`
	Moderator    string     `json:"moderator"`
	Questions    []Question `json:"questions"`
}

type Evaluator struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Student struct {
	ID   string `json:"id"`
	Roll string `json:"roll"`
	Name string `json:"name"`
}

type Page struct {
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Set    string `json:"set"` // PageTemplate, PageNone or a question ID
}

type Booklet struct {
	ID        string `json:"id"`
	TestID    string `json:"testId"`
	StudentID string `json:"studentId"`
	Pages     []Page `json:"pages"`
	Uploaded  string `json:"uploaded"`
	Withdrawn string `json:"withdrawn"` // reason; a withdrawn booklet is kept but counts nowhere
}

type Score struct {
	CriterionID string `json:"criterionId"`
	Name        string `json:"name"` // snapshot of the rubric at the time of marking
	Max         Marks  `json:"max"`
	Awarded     Marks  `json:"awarded"`
}

type Annotation struct {
	Page int    `json:"page"` // booklet page number, 1-based
	X    int    `json:"x"`    // image pixels from the left
	Y    int    `json:"y"`    // image pixels from the top
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Entry is one assessment in the append-only log. It is never edited or
// deleted: a correction is a new entry naming the one it supersedes.
type Entry struct {
	Seq         int          `json:"seq"`
	Recorded    string       `json:"recorded"` // when the tool stored it (UTC), not a user-typed date
	BookletID   string       `json:"bookletId"`
	QuestionID  string       `json:"questionId"`
	EvaluatorID string       `json:"evaluatorId"`
	Role        string       `json:"role"`
	Attempted   bool         `json:"attempted"`
	Scores      []Score      `json:"scores"`
	Feedback    string       `json:"feedback"`
	Annotations []Annotation `json:"annotations"`
	Pages       []int        `json:"pages"`      // the pages this evaluator was shown
	Saw         []int        `json:"saw"`        // moderator: the entries decided between
	Supersedes  int          `json:"supersedes"` // 0 = an original
	Reason      string       `json:"reason"`
}

// Total is the sum of the awarded scores.
func (e Entry) Total() Marks {
	var t Marks
	for _, s := range e.Scores {
		t += s.Awarded
	}
	return t
}

type Register struct {
	Tests      []Test      `json:"tests"`
	Evaluators []Evaluator `json:"evaluators"`
	Students   []Student   `json:"students"`
	Booklets   []Booklet   `json:"booklets"`
	Entries    []Entry     `json:"entries"`
}

// New is an empty register whose lists are empty, never nil: a fresh install
// must send [] to the interface, not null.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise replaces nil slices so the JSON and the UI never see null.
func (r *Register) Normalise() {
	if r.Tests == nil {
		r.Tests = []Test{}
	}
	if r.Evaluators == nil {
		r.Evaluators = []Evaluator{}
	}
	if r.Students == nil {
		r.Students = []Student{}
	}
	if r.Booklets == nil {
		r.Booklets = []Booklet{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	for i := range r.Tests {
		if r.Tests[i].Questions == nil {
			r.Tests[i].Questions = []Question{}
		}
		for j := range r.Tests[i].Questions {
			if r.Tests[i].Questions[j].Criteria == nil {
				r.Tests[i].Questions[j].Criteria = []Criterion{}
			}
		}
	}
	for i := range r.Booklets {
		if r.Booklets[i].Pages == nil {
			r.Booklets[i].Pages = []Page{}
		}
	}
	for i := range r.Entries {
		e := &r.Entries[i]
		if e.Scores == nil {
			e.Scores = []Score{}
		}
		if e.Annotations == nil {
			e.Annotations = []Annotation{}
		}
		if e.Pages == nil {
			e.Pages = []int{}
		}
		if e.Saw == nil {
			e.Saw = []int{}
		}
	}
}

// Key folds a name for matching: case, spaces and punctuation removed, so
// "GS-2 Polity", "gs2 polity" and "GS2 – POLITY" are one topic.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---------- lookups ----------

func (r *Register) Test(id string) (*Test, bool) {
	for i := range r.Tests {
		if r.Tests[i].ID == id {
			return &r.Tests[i], true
		}
	}
	return nil, false
}

func (t *Test) Question(id string) (*Question, bool) {
	for i := range t.Questions {
		if t.Questions[i].ID == id {
			return &t.Questions[i], true
		}
	}
	return nil, false
}

func (r *Register) Evaluator(id string) (Evaluator, bool) {
	for _, e := range r.Evaluators {
		if e.ID == id {
			return e, true
		}
	}
	return Evaluator{}, false
}

func (r *Register) Student(id string) (Student, bool) {
	for _, s := range r.Students {
		if s.ID == id {
			return s, true
		}
	}
	return Student{}, false
}

func (r *Register) Booklet(id string) (*Booklet, bool) {
	for i := range r.Booklets {
		if r.Booklets[i].ID == id {
			return &r.Booklets[i], true
		}
	}
	return nil, false
}

func (r *Register) EntryBySeq(seq int) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Seq == seq {
			return e, true
		}
	}
	return Entry{}, false
}

// entriesForTest counts log entries on any booklet of the test, and per question.
func (r *Register) entriesForTest(testID string) (total int, perQuestion map[string]int) {
	perQuestion = map[string]int{}
	booklets := map[string]bool{}
	for _, b := range r.Booklets {
		if b.TestID == testID {
			booklets[b.ID] = true
		}
	}
	for _, e := range r.Entries {
		if booklets[e.BookletID] {
			total++
			perQuestion[e.QuestionID]++
		}
	}
	return total, perQuestion
}

// ---------- people ----------

// PutEvaluator adds (empty ID) or renames an evaluator. Two names that fold to
// the same Key are refused: "A. Rao" and "a rao" would otherwise be two people.
func (r *Register) PutEvaluator(e Evaluator, newID func() string) (Evaluator, error) {
	e.Name = strings.TrimSpace(e.Name)
	if Key(e.Name) == "" {
		return e, fmt.Errorf("an evaluator needs a name")
	}
	if len(e.Name) > 120 {
		return e, fmt.Errorf("an evaluator's name is limited to 120 characters")
	}
	for _, o := range r.Evaluators {
		if o.ID != e.ID && Key(o.Name) == Key(e.Name) {
			return e, fmt.Errorf("%q looks the same as the evaluator %q already on the list", e.Name, o.Name)
		}
	}
	if e.ID == "" {
		e.ID = newID()
		r.Evaluators = append(r.Evaluators, e)
		return e, nil
	}
	for i := range r.Evaluators {
		if r.Evaluators[i].ID == e.ID {
			r.Evaluators[i].Name = e.Name
			return e, nil
		}
	}
	return e, fmt.Errorf("no evaluator %s", e.ID)
}

// PutStudent adds (empty ID) or corrects a student. Roll numbers are matched
// on Key, so "R-101" and "r101" cannot be two students.
func (r *Register) PutStudent(s Student, newID func() string) (Student, error) {
	s.Roll, s.Name = strings.TrimSpace(s.Roll), strings.TrimSpace(s.Name)
	if Key(s.Roll) == "" {
		return s, fmt.Errorf("a student needs a roll number")
	}
	if len(s.Roll) > 40 || len(s.Name) > 120 {
		return s, fmt.Errorf("roll numbers are limited to 40 characters and names to 120")
	}
	for _, o := range r.Students {
		if o.ID != s.ID && Key(o.Roll) == Key(s.Roll) {
			return s, fmt.Errorf("roll number %q looks the same as %q (%s), already on the list", s.Roll, o.Roll, o.Name)
		}
	}
	if s.ID == "" {
		s.ID = newID()
		r.Students = append(r.Students, s)
		return s, nil
	}
	for i := range r.Students {
		if r.Students[i].ID == s.ID {
			r.Students[i].Roll, r.Students[i].Name = s.Roll, s.Name
			return s, nil
		}
	}
	return s, fmt.Errorf("no student %s", s.ID)
}

// ---------- tests and rubrics ----------

// PutTest adds (empty ID) or replaces a test. Once marking has begun the parts
// that past marks are read against are locked: the step, the tolerance, the
// reconciliation rule, and each marked question's criteria and maxima. The
// returned warnings name marked answers whose pages a template change moves.
func (r *Register) PutTest(t Test, newID func() string) (Test, []string, error) {
	t.Code, t.Name, t.Date = strings.TrimSpace(t.Code), strings.TrimSpace(t.Name), strings.TrimSpace(t.Date)
	if Key(t.Code) == "" || t.Name == "" {
		return t, nil, fmt.Errorf("a test needs a short code and a name")
	}
	if !ValidStep(t.Step) {
		return t, nil, fmt.Errorf("the marking step must be 0.25, 0.5 or 1")
	}
	if t.TolerancePct < 0 || t.TolerancePct > 100 {
		return t, nil, fmt.Errorf("the tolerance is a percentage of the question's marks, from 0 to 100")
	}
	if t.Reconcile != ReconcileFirst && t.Reconcile != ReconcileMean {
		return t, nil, fmt.Errorf("choose how agreed double marks are reconciled")
	}
	if t.Moderator != "" {
		if _, ok := r.Evaluator(t.Moderator); !ok {
			return t, nil, fmt.Errorf("the moderator is not on the evaluator list")
		}
	}
	for _, o := range r.Tests {
		if o.ID != t.ID && Key(o.Code) == Key(t.Code) {
			return t, nil, fmt.Errorf("test code %q looks the same as %q, already used", t.Code, o.Code)
		}
	}
	if t.Questions == nil {
		t.Questions = []Question{}
	}
	var prior *Test
	if t.ID != "" {
		if p, ok := r.Test(t.ID); ok {
			prior = p
		}
	}
	nos := map[string]bool{}
	for i := range t.Questions {
		q := &t.Questions[i]
		q.No, q.Topic = strings.TrimSpace(q.No), strings.TrimSpace(q.Topic)
		// IDs are the server's: one the stored test does not know is replaced, so a
		// client cannot collide two questions or criteria by sending the same ID.
		var oldQ *Question
		if prior != nil {
			oldQ, _ = prior.Question(q.ID)
		}
		if oldQ == nil || seenQuestionID(t.Questions[:i], q.ID) {
			q.ID = newID()
		}
		for j := range q.Criteria {
			known := false
			if oldQ != nil {
				for _, c := range oldQ.Criteria {
					known = known || c.ID == q.Criteria[j].ID
				}
			}
			for _, c := range q.Criteria[:j] {
				known = known && c.ID != q.Criteria[j].ID
			}
			if !known {
				q.Criteria[j].ID = newID()
			}
		}
		label := "question " + q.No
		if Key(q.No) == "" {
			return t, nil, fmt.Errorf("question %d needs a number", i+1)
		}
		if nos[Key(q.No)] {
			return t, nil, fmt.Errorf("two questions are numbered %q", q.No)
		}
		nos[Key(q.No)] = true
		if Key(q.Topic) == "" {
			return t, nil, fmt.Errorf("%s needs a topic: the weakness analytics are by topic", label)
		}
		if len(q.Criteria) == 0 {
			return t, nil, fmt.Errorf("%s needs at least one rubric criterion", label)
		}
		cnames := map[string]bool{}
		for j := range q.Criteria {
			c := &q.Criteria[j]
			c.Name = strings.TrimSpace(c.Name)
			if Key(c.Name) == "" {
				return t, nil, fmt.Errorf("%s: criterion %d needs a name", label, j+1)
			}
			if cnames[Key(c.Name)] {
				return t, nil, fmt.Errorf("%s: two criteria are called %q", label, c.Name)
			}
			cnames[Key(c.Name)] = true
			if c.Max <= 0 || c.Max%t.Step != 0 {
				return t, nil, fmt.Errorf("%s: %q must carry more than 0 marks, in steps of %s", label, c.Name, t.Step)
			}
		}
		if q.FirstPage < 0 || q.LastPage < q.FirstPage || (q.FirstPage == 0) != (q.LastPage == 0) || q.LastPage > 500 {
			return t, nil, fmt.Errorf("%s: the page range must be from one page number to the same or a later one", label)
		}
		for _, ev := range []string{q.Evaluator, q.Second} {
			if _, ok := r.Evaluator(ev); ev != "" && !ok {
				return t, nil, fmt.Errorf("%s: the assigned evaluator is not on the list", label)
			}
		}
		if q.Second != "" && q.Second == q.Evaluator {
			return t, nil, fmt.Errorf("%s: the second evaluator must be a different person from the first", label)
		}
	}
	for i, a := range t.Questions {
		for _, b := range t.Questions[i+1:] {
			if a.FirstPage > 0 && b.FirstPage > 0 && a.FirstPage <= b.LastPage && b.FirstPage <= a.LastPage {
				return t, nil, fmt.Errorf("questions %s and %s share booklet pages in the template", a.No, b.No)
			}
		}
	}

	if t.ID == "" {
		t.ID = newID()
		r.Tests = append(r.Tests, t)
		return t, nil, nil
	}
	old, ok := r.Test(t.ID)
	if !ok {
		return t, nil, fmt.Errorf("no test %s", t.ID)
	}
	total, per := r.entriesForTest(t.ID)
	if total > 0 && (t.Step != old.Step || t.TolerancePct != old.TolerancePct || t.Reconcile != old.Reconcile) {
		return t, nil, fmt.Errorf("%d assessments already exist on this test: the step, tolerance and reconciliation rule they were judged by cannot change now", total)
	}
	for _, oq := range old.Questions {
		n := per[oq.ID]
		if n == 0 {
			continue
		}
		nq, ok := t.Question(oq.ID)
		if !ok {
			return t, nil, fmt.Errorf("question %s has %d assessments and cannot be removed", oq.No, n)
		}
		if !sameRubric(oq.Criteria, nq.Criteria) {
			return t, nil, fmt.Errorf("question %s has %d assessments: its criteria and their maximum marks are locked (names and guidance can still be reworded)", oq.No, n)
		}
		if oq.Second != "" && nq.Second == "" && r.hasRole(oq.ID, RoleSecond) {
			return t, nil, fmt.Errorf("question %s already has second markings: it cannot go back to single marking", oq.No)
		}
	}
	saved := *old
	*old = t
	warnings := r.staleAfterTemplateChange(t.ID, saved)
	return t, warnings, nil
}

func seenQuestionID(qs []Question, id string) bool {
	for _, q := range qs {
		if q.ID == id {
			return true
		}
	}
	return false
}

func sameRubric(a, b []Criterion) bool {
	if len(a) != len(b) {
		return false
	}
	max := map[string]Marks{}
	for _, c := range a {
		max[c.ID] = c.Max
	}
	for _, c := range b {
		if m, ok := max[c.ID]; !ok || m != c.Max {
			return false
		}
	}
	return true
}

func (r *Register) hasRole(questionID, role string) bool {
	for _, e := range r.Entries {
		if e.QuestionID == questionID && e.Role == role {
			return true
		}
	}
	return false
}

// staleAfterTemplateChange names the current assessments that were made on
// different pages from the ones the new template gives their question.
func (r *Register) staleAfterTemplateChange(testID string, before Test) []string {
	var out []string
	t, _ := r.Test(testID)
	for _, b := range r.Booklets {
		if b.TestID != testID || b.Withdrawn != "" {
			continue
		}
		for _, q := range t.Questions {
			oq, existed := before.Question(q.ID)
			if !existed || (oq.FirstPage == q.FirstPage && oq.LastPage == q.LastPage) {
				continue
			}
			now := PagesFor(t, &b, q.ID)
			for _, e := range r.current(b.ID, q.ID) {
				if !sameInts(e.Pages, now) {
					out = append(out, fmt.Sprintf("roll %s, question %s: marked on pages %v, now pages %v — needs re-marking", r.roll(b.StudentID), q.No, e.Pages, now))
					break
				}
			}
		}
	}
	return out
}

func (r *Register) roll(studentID string) string {
	s, _ := r.Student(studentID)
	return s.Roll
}

// ---------- booklets and pages ----------

// AddBooklet records an uploaded booklet. A student has one live booklet per
// test; a wrong upload is withdrawn (kept, with a reason) before another goes in.
func (r *Register) AddBooklet(b Booklet) error {
	if _, ok := r.Test(b.TestID); !ok {
		return fmt.Errorf("no such test")
	}
	if _, ok := r.Student(b.StudentID); !ok {
		return fmt.Errorf("no such student")
	}
	if len(b.Pages) == 0 {
		return fmt.Errorf("a booklet needs at least one page image")
	}
	for _, o := range r.Booklets {
		if o.TestID == b.TestID && o.StudentID == b.StudentID && o.Withdrawn == "" {
			return fmt.Errorf("roll %s already has a booklet for this test: add the missing pages to it, or withdraw it first", r.roll(b.StudentID))
		}
	}
	r.Booklets = append(r.Booklets, b)
	return nil
}

// AppendPages adds pages found later (an extra sheet). They follow the
// template like any other page, so pages past the template are unattributed
// until someone says which question they belong to.
func (r *Register) AppendPages(bookletID string, pages []Page) error {
	b, ok := r.Booklet(bookletID)
	if !ok || b.Withdrawn != "" {
		return fmt.Errorf("no live booklet %s", bookletID)
	}
	if len(pages) == 0 {
		return fmt.Errorf("no pages to add")
	}
	b.Pages = append(b.Pages, pages...)
	return nil
}

// SetPage attributes one page: PageTemplate, PageNone or a question of the test.
// It returns the marked answers the change leaves on different pages.
func (r *Register) SetPage(bookletID string, page int, set string) ([]string, error) {
	b, ok := r.Booklet(bookletID)
	if !ok || b.Withdrawn != "" {
		return nil, fmt.Errorf("no live booklet %s", bookletID)
	}
	if page < 1 || page > len(b.Pages) {
		return nil, fmt.Errorf("the booklet has no page %d", page)
	}
	t, _ := r.Test(b.TestID)
	if set != PageTemplate && set != PageNone {
		if _, ok := t.Question(set); !ok {
			return nil, fmt.Errorf("that is not a question of this test")
		}
	}
	before := map[string][]int{}
	for _, q := range t.Questions {
		before[q.ID] = PagesFor(t, b, q.ID)
	}
	b.Pages[page-1].Set = set
	var warnings []string
	for _, q := range t.Questions {
		now := PagesFor(t, b, q.ID)
		if sameInts(before[q.ID], now) {
			continue
		}
		if len(r.current(b.ID, q.ID)) > 0 {
			warnings = append(warnings, fmt.Sprintf("question %s was already marked on pages %v; it now has pages %v and must be marked again before its result counts", q.No, before[q.ID], now))
		}
	}
	return warnings, nil
}

// Withdraw takes a booklet out of every count, keeping it and its marks.
func (r *Register) Withdraw(bookletID, reason string) error {
	b, ok := r.Booklet(bookletID)
	if !ok || b.Withdrawn != "" {
		return fmt.Errorf("no live booklet %s", bookletID)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("say why the booklet is withdrawn")
	}
	b.Withdrawn = reason
	return nil
}

// Attribution is where a booklet page goes: a question ID, PageNone, or "" when
// nothing claims it.
func Attribution(t *Test, b *Booklet, page int) string {
	p := b.Pages[page-1]
	if p.Set != PageTemplate {
		return p.Set
	}
	for _, q := range t.Questions {
		if q.FirstPage > 0 && page >= q.FirstPage && page <= q.LastPage {
			return q.ID
		}
	}
	return ""
}

// PagesFor lists the booklet pages that belong to a question, in order.
func PagesFor(t *Test, b *Booklet, questionID string) []int {
	out := []int{}
	for i := range b.Pages {
		if Attribution(t, b, i+1) == questionID {
			out = append(out, i+1)
		}
	}
	return out
}

// Unattributed lists pages nothing claims. While any exist the booklet's result
// is not final: an extra answer sheet must not go unread.
func Unattributed(t *Test, b *Booklet) []int {
	out := []int{}
	for i := range b.Pages {
		if Attribution(t, b, i+1) == "" {
			out = append(out, i+1)
		}
	}
	return out
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---------- the assessment log ----------

// current returns the entries no other entry supersedes, for one answer.
// It depends on the supersede links only, never on the order entries were
// recorded in, so a correction recorded late reads the same as one in order.
func (r *Register) current(bookletID, questionID string) []Entry {
	superseded := map[int]bool{}
	for _, e := range r.Entries {
		if e.Supersedes != 0 {
			superseded[e.Supersedes] = true
		}
	}
	var out []Entry
	for _, e := range r.Entries {
		if e.BookletID == bookletID && e.QuestionID == questionID && !superseded[e.Seq] {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// Current is the live entry for one role on one answer.
func (r *Register) Current(bookletID, questionID, role string) (Entry, bool) {
	for _, e := range r.current(bookletID, questionID) {
		if e.Role == role {
			return e, true
		}
	}
	return Entry{}, false
}

// History is every entry on one answer, oldest first, superseded ones included.
func (r *Register) History(bookletID, questionID string) []Entry {
	var out []Entry
	for _, e := range r.Entries {
		if e.BookletID == bookletID && e.QuestionID == questionID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// Submission is what an evaluator sends: the scores by criterion ID.
type Submission struct {
	BookletID   string           `json:"bookletId"`
	QuestionID  string           `json:"questionId"`
	EvaluatorID string           `json:"evaluatorId"`
	Role        string           `json:"role"`
	Attempted   bool             `json:"attempted"`
	Scores      map[string]Marks `json:"scores"`
	Feedback    string           `json:"feedback"`
	Annotations []Annotation     `json:"annotations"`
	Supersedes  int              `json:"supersedes"`
	Reason      string           `json:"reason"`
}

// Record validates a submission and appends it to the log. The pages, the
// rubric snapshot and (for a moderator) the entries decided between are taken
// from the register, never from the client.
func (r *Register) Record(s Submission, recorded string) (Entry, error) {
	b, ok := r.Booklet(s.BookletID)
	if !ok || b.Withdrawn != "" {
		return Entry{}, fmt.Errorf("no live booklet %s", s.BookletID)
	}
	t, _ := r.Test(b.TestID)
	q, ok := t.Question(s.QuestionID)
	if !ok {
		return Entry{}, fmt.Errorf("that question is not on this test")
	}
	var assigned string
	switch s.Role {
	case RoleFirst:
		assigned = q.Evaluator
	case RoleSecond:
		assigned = q.Second
	case RoleModerator:
		assigned = t.Moderator
	default:
		return Entry{}, fmt.Errorf("unknown role %q", s.Role)
	}
	if assigned == "" || assigned != s.EvaluatorID {
		return Entry{}, fmt.Errorf("this answer is not assigned to you as the %s evaluator", s.Role)
	}
	e := Entry{
		BookletID: b.ID, QuestionID: q.ID, EvaluatorID: s.EvaluatorID, Role: s.Role,
		Attempted: s.Attempted, Feedback: strings.TrimSpace(s.Feedback), Supersedes: s.Supersedes,
		Reason: strings.TrimSpace(s.Reason), Recorded: recorded,
		Pages: PagesFor(t, b, q.ID), Scores: []Score{}, Annotations: []Annotation{}, Saw: []int{},
	}
	if len(e.Feedback) > 4000 || len(e.Reason) > 1000 {
		return Entry{}, fmt.Errorf("feedback is limited to 4000 characters and a reason to 1000")
	}
	if s.Attempted && len(e.Pages) == 0 {
		return Entry{}, fmt.Errorf("no booklet pages belong to question %s: attribute its pages before marking it as attempted", q.No)
	}
	for id := range s.Scores {
		found := false
		for _, c := range q.Criteria {
			found = found || c.ID == id
		}
		if !found {
			return Entry{}, fmt.Errorf("a score was sent for a criterion this question does not have")
		}
	}
	for _, c := range q.Criteria {
		v, given := s.Scores[c.ID]
		if !s.Attempted {
			if given && v != 0 {
				return Entry{}, fmt.Errorf("an answer marked not attempted cannot carry marks")
			}
			v = 0
		} else if !given {
			return Entry{}, fmt.Errorf("give a mark for %q (0 is a mark; a blank is not)", c.Name)
		}
		if v < 0 || v > c.Max {
			return Entry{}, fmt.Errorf("%q is out of %s; %s is not possible", c.Name, c.Max, v)
		}
		if v%t.Step != 0 {
			return Entry{}, fmt.Errorf("%q: %s is not in steps of %s", c.Name, v, t.Step)
		}
		e.Scores = append(e.Scores, Score{CriterionID: c.ID, Name: c.Name, Max: c.Max, Awarded: v})
	}
	if len(s.Annotations) > 300 {
		return Entry{}, fmt.Errorf("too many annotations on one answer")
	}
	for _, a := range s.Annotations {
		if !containsInt(e.Pages, a.Page) {
			return Entry{}, fmt.Errorf("an annotation is on page %d, which is not part of this answer", a.Page)
		}
		p := b.Pages[a.Page-1]
		if a.X < 0 || a.Y < 0 || a.X > p.Width || a.Y > p.Height {
			return Entry{}, fmt.Errorf("an annotation lies outside page %d", a.Page)
		}
		if !containsString(AnnotationKinds, a.Kind) {
			return Entry{}, fmt.Errorf("unknown annotation kind %q", a.Kind)
		}
		a.Text = strings.TrimSpace(a.Text)
		if a.Kind == "note" && a.Text == "" {
			return Entry{}, fmt.Errorf("a note annotation needs its text")
		}
		if len(a.Text) > 500 {
			return Entry{}, fmt.Errorf("an annotation is limited to 500 characters")
		}
		e.Annotations = append(e.Annotations, a)
	}

	live, has := r.Current(b.ID, q.ID, s.Role)
	switch {
	case has && s.Supersedes != live.Seq:
		return Entry{}, fmt.Errorf("this answer already has a %s assessment (entry %d): a correction must name it, and say why", s.Role, live.Seq)
	case !has && s.Supersedes != 0:
		return Entry{}, fmt.Errorf("entry %d is not the live %s assessment of this answer", s.Supersedes, s.Role)
	case has && e.Reason == "":
		return Entry{}, fmt.Errorf("say why the earlier assessment is being corrected")
	}
	// One person's two markings must never read as double marking, whatever reassignment happened in between.
	if other, ok := map[string]string{RoleFirst: RoleSecond, RoleSecond: RoleFirst}[s.Role]; ok {
		if o, has := r.Current(b.ID, q.ID, other); has && o.EvaluatorID == s.EvaluatorID {
			return Entry{}, fmt.Errorf("you made the %s marking of this answer: its %s marking must be by a different evaluator", other, s.Role)
		}
	}
	if s.Role == RoleSecond {
		if _, ok := r.Current(b.ID, q.ID, RoleFirst); !ok {
			return Entry{}, fmt.Errorf("the first evaluator has not marked this answer yet")
		}
	}
	if s.Role == RoleModerator {
		first, ok := r.Current(b.ID, q.ID, RoleFirst)
		if !ok {
			return Entry{}, fmt.Errorf("there is nothing to moderate: the first evaluator has not marked this answer")
		}
		e.Saw = append(e.Saw, first.Seq)
		if q.Second != "" {
			second, ok := r.Current(b.ID, q.ID, RoleSecond)
			if !ok {
				return Entry{}, fmt.Errorf("the second evaluator has not marked this answer yet")
			}
			e.Saw = append(e.Saw, second.Seq)
		}
		if e.Reason == "" {
			return Entry{}, fmt.Errorf("a moderator's decision needs a reason the evaluators can read")
		}
	}
	e.Seq = 1
	for _, o := range r.Entries {
		if o.Seq >= e.Seq {
			e.Seq = o.Seq + 1
		}
	}
	r.Entries = append(r.Entries, e)
	return e, nil
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func containsString(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
