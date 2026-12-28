package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/descriptive-answer-sheet-evaluation/internal/marking"
)

type harness struct {
	t   *testing.T
	srv *httptest.Server
	dir string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenStore(filepath.Join(dir, "x-data.json"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	s, err := NewServer(store, ui)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, srv: httptest.NewServer(s), dir: dir}
	t.Cleanup(h.srv.Close)
	return h
}

func (h *harness) do(method, path string, body any, out any) int {
	h.t.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			h.t.Fatalf("%s %s: %s", method, path, raw)
		}
	}
	return res.StatusCode
}

func pngBytes(w, hgt int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, w, hgt)))
	return b.Bytes()
}

func (h *harness) upload(path string, fields map[string]string, pages ...[]byte) (int, map[string]any) {
	h.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for i, p := range pages {
		fw, _ := mw.CreateFormFile("page", fmt.Sprintf("scan-%d.png", i+1))
		fw.Write(p)
	}
	mw.Close()
	res, err := http.Post(h.srv.URL+path, mw.FormDataContentType(), &body)
	if err != nil {
		h.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// setupFlow makes two evaluators, a moderator, a student, and a test with one
// double-marked question on pages 1-2, then uploads a two-page booklet.
func setupFlow(h *harness) (marking.Test, string, [3]marking.Evaluator) {
	var evs [3]marking.Evaluator
	for i, n := range []string{"Asha Rao", "Vikram Iyer", "Meera Nair"} {
		h.do("PUT", "/api/evaluator", marking.Evaluator{Name: n}, &evs[i])
	}
	var st marking.Student
	h.do("PUT", "/api/student", marking.Student{Roll: "R-7", Name: "S"}, &st)
	var tr struct {
		Test marking.Test `json:"test"`
	}
	code := h.do("PUT", "/api/test", marking.Test{Code: "M1", Name: "Mock 1", Step: 50, TolerancePct: 20, Reconcile: marking.ReconcileFirst, Moderator: evs[2].ID,
		Questions: []marking.Question{{No: "1", Topic: "Ethics", FirstPage: 1, LastPage: 2, Evaluator: evs[0].ID, Second: evs[1].ID, ModelAnswer: "MODEL-ANSWER-TEXT",
			Criteria: []marking.Criterion{{Name: "Content", Max: 1000}}}}}, &tr)
	if code != 200 {
		h.t.Fatalf("test: %d", code)
	}
	code, out := h.upload("/api/booklet", map[string]string{"test": tr.Test.ID, "student": st.ID}, pngBytes(400, 560), pngBytes(400, 560))
	if code != 200 {
		h.t.Fatalf("upload: %d %v", code, out)
	}
	return tr.Test, out["bookletId"].(string), evs
}

func TestUploadMarkModerateAndCopy(t *testing.T) {
	h := newHarness(t)
	tt, bid, evs := setupFlow(h)
	q := tt.Questions[0]
	crit := q.Criteria[0].ID

	// The image files exist, privately, beside the data file.
	files, _ := filepath.Glob(filepath.Join(h.dir, "x-data-scans", bid, "*.png"))
	if len(files) != 2 {
		t.Fatalf("scans: %v", files)
	}
	if info, _ := os.Stat(files[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("scan mode %v", info.Mode().Perm())
	}
	res, _ := http.Get(h.srv.URL + "/scan/" + bid + "/2")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("scan served %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	var e1 marking.Entry
	if c := h.do("POST", "/api/assess", marking.Submission{BookletID: bid, QuestionID: q.ID, EvaluatorID: evs[0].ID, Role: marking.RoleFirst, Attempted: true,
		Scores: map[string]marking.Marks{crit: 800}, Feedback: "Good structure",
		Annotations: []marking.Annotation{{Page: 2, X: 100, Y: 200, Kind: "note", Text: "add a case study"}}}, &e1); c != 200 {
		t.Fatalf("first marking: %d", c)
	}

	// Second marking is blind: the task view for the second evaluator carries no first marks.
	raw := get(t, h.srv.URL+"/api/task?booklet="+bid+"&question="+q.ID+"&evaluator="+evs[1].ID+"&role=second")
	if strings.Contains(raw, "Good structure") || strings.Contains(raw, "case study") || strings.Contains(raw, `"first"`) {
		t.Fatalf("the second evaluator was shown the first marking: %s", raw)
	}
	if !strings.Contains(raw, "MODEL-ANSWER-TEXT") {
		t.Fatal("the evaluator was not shown the model answer")
	}
	if c := h.do("GET", "/api/task?booklet="+bid+"&question="+q.ID+"&evaluator="+evs[0].ID+"&role=second", nil, nil); c != 400 {
		t.Fatalf("an evaluator opened a role not theirs: %d", c)
	}
	h.do("POST", "/api/assess", marking.Submission{BookletID: bid, QuestionID: q.ID, EvaluatorID: evs[1].ID, Role: marking.RoleSecond, Attempted: true,
		Scores: map[string]marking.Marks{crit: 400}}, nil)

	// The copy is provisional while the answer waits for the moderator, and says so.
	copyHTML := get(t, h.srv.URL+"/copy/"+bid)
	if !strings.Contains(copyHTML, "PROVISIONAL") || !strings.Contains(copyHTML, "differ by 4") {
		t.Fatalf("copy should be provisional with the reason: %s", copyHTML)
	}
	modRaw := get(t, h.srv.URL+"/api/task?booklet="+bid+"&question="+q.ID+"&evaluator="+evs[2].ID+"&role=moderator")
	if !strings.Contains(modRaw, "Good structure") {
		t.Fatal("the moderator must see both markings")
	}
	if c := h.do("POST", "/api/assess", marking.Submission{BookletID: bid, QuestionID: q.ID, EvaluatorID: evs[2].ID, Role: marking.RoleModerator, Attempted: true,
		Scores: map[string]marking.Marks{crit: 650}, Reason: "both missed half the dimensions"}, nil); c != 200 {
		t.Fatalf("moderation: %d", c)
	}
	copyHTML = get(t, h.srv.URL+"/copy/"+bid)
	for _, want := range []string{"Final result: 6.5 out of 10", "moderated", "add a case study", "Decision: both missed half the dimensions", `href="/scan/` + bid + `/2"`, "<svg viewBox=\"0 0 400 560\""} {
		if !strings.Contains(copyHTML, want) {
			t.Errorf("copy lacks %q", want)
		}
	}
	if strings.Contains(copyHTML, "style=") {
		t.Error("the copy carries an inline style attribute, which its own policy blocks")
	}

	// CSV is named by the test code, never by a student.
	res, _ = http.Get(h.srv.URL + "/api/marks.csv?test=" + tt.ID)
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="marks-m1.csv"` {
		t.Errorf("filename %q", cd)
	}
}

func TestUploadRefusesNonImagesAndDuplicates(t *testing.T) {
	h := newHarness(t)
	tt, bid, _ := setupFlow(h)
	var state struct {
		Students []marking.Student `json:"students"`
	}
	h.do("GET", "/api/state", nil, &state)
	code, out := h.upload("/api/booklet", map[string]string{"test": tt.ID, "student": state.Students[0].ID}, pngBytes(10, 10))
	if code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "already has a booklet") {
		t.Fatalf("duplicate booklet: %d %v", code, out)
	}
	code, out = h.upload("/api/booklet/pages?booklet="+bid, nil, []byte("%PDF-1.4 not an image"))
	if code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "not a JPEG or PNG") {
		t.Fatalf("a PDF accepted as a page: %d %v", code, out)
	}
	// A refused upload leaves no image behind.
	files, _ := filepath.Glob(filepath.Join(h.dir, "x-data-scans", "*", "*"))
	if len(files) != 2 {
		t.Fatalf("files left after refusals: %v", files)
	}
	// An extra sheet appended is unattributed and blocks the result.
	code, _ = h.upload("/api/booklet/pages?booklet="+bid, nil, pngBytes(10, 10))
	if code != 200 {
		t.Fatal(code)
	}
	var st2 struct {
		Booklets []bookletView `json:"booklets"`
	}
	h.do("GET", "/api/state", nil, &st2)
	if u := st2.Booklets[0].Unattributed; len(u) != 1 || u[0] != 3 {
		t.Fatalf("unattributed %v", u)
	}
}

func TestFreshInstallSendsEmptyListsNotNull(t *testing.T) {
	h := newHarness(t)
	raw := get(t, h.srv.URL+"/api/state")
	for _, k := range []string{"tests", "evaluators", "students", "booklets"} {
		if !strings.Contains(raw, `"`+k+`":[]`) {
			t.Errorf("%s is not an empty list on a fresh install: %s", k, raw)
		}
	}
	if raw := get(t, h.srv.URL+"/api/overview"); strings.TrimSpace(raw) != "[]" {
		t.Errorf("overview: %s", raw)
	}
}

func TestCrossSiteWriteRefused(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest("PUT", h.srv.URL+"/api/evaluator", strings.NewReader(`{"name":"X"}`))
	req.Header.Set("Origin", "http://evil.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("a cross-site write got %d", res.StatusCode)
	}
}

func TestUnknownFieldsAndBadIDsRefused(t *testing.T) {
	h := newHarness(t)
	if c := h.do("PUT", "/api/evaluator", map[string]string{"name": "X", "admin": "1"}, nil); c != 400 {
		t.Fatalf("unknown field accepted: %d", c)
	}
	if c := h.do("GET", "/api/results?test=nope", nil, nil); c != 404 {
		t.Fatalf("results of no test: %d", c)
	}
	res, _ := http.Get(h.srv.URL + "/scan/nope/1")
	if res.StatusCode != 404 {
		t.Fatalf("scan of no booklet: %d", res.StatusCode)
	}
}

func TestDamagedDataFileRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"tests":[`,
		// The tool always writes every list, as [] when empty: a null or missing one is a lost part of the record.
		"null.json":         "null",
		"null-entries.json": `{"tests":[],"evaluators":[],"students":[],"booklets":[],"entries":null}`,
		"no-entries.json":   `{"tests":[],"evaluators":[],"students":[],"booklets":[]}`,
	} {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(content), 0o600)
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s opened as if it were a register", name)
		}
	}
	if s, err := OpenStore(filepath.Join(dir, "new.json")); err != nil || s.ScansDir() != filepath.Join(dir, "new-scans") {
		t.Fatalf("a new file: %v %v", s, err)
	}
}

func TestStoreKeepsMemoryWhenWriteFails(t *testing.T) {
	dir := t.TempDir()
	s, _ := OpenStore(filepath.Join(dir, "d.json"))
	err := s.Write(func(r *marking.Register) error {
		r.Evaluators = append(r.Evaluators, marking.Evaluator{ID: "x", Name: "X"})
		return fmt.Errorf("refused")
	})
	if err == nil {
		t.Fatal("expected the error")
	}
	s.Read(func(r *marking.Register) {
		if len(r.Evaluators) != 0 {
			t.Fatal("a refused write changed memory")
		}
	})
	s.Write(func(r *marking.Register) error { _, e := r.PutEvaluator(marking.Evaluator{Name: "Y"}, newID); return e })
	again, err := OpenStore(filepath.Join(dir, "d.json"))
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(r *marking.Register) {
		if len(r.Evaluators) != 1 || r.Evaluators[0].Name != "Y" {
			t.Fatalf("restart lost the evaluator: %+v", r.Evaluators)
		}
	})
}

func get(t *testing.T, url string) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return string(raw)
}
