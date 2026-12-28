package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/descriptive-answer-sheet-evaluation/internal/marking"
)

// maxBodyBytes caps every JSON request body.
const maxBodyBytes = 4 << 20

// Server wires the interface, the JSON API, the page images and the printable
// copy over one Store. Everything is same-origin on the loopback address.
type Server struct {
	store *Store
	ui    fs.FS
	copy  *template.Template
	mux   *http.ServeMux
}

func NewServer(store *Store, ui fs.FS) (*Server, error) {
	tpl, err := template.New("copy.html").Funcs(copyFuncs).ParseFS(templateFiles, "templates/copy.html")
	if err != nil {
		return nil, fmt.Errorf("could not read the copy template: %w", err)
	}
	s := &Server{store: store, ui: ui, copy: tpl, mux: http.NewServeMux()}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/overview", s.handleOverview)
	s.mux.HandleFunc("GET /api/queue", s.handleQueue)
	s.mux.HandleFunc("GET /api/task", s.handleTask)
	s.mux.HandleFunc("GET /api/results", s.handleResults)
	s.mux.HandleFunc("GET /api/analytics", s.handleAnalytics)
	s.mux.HandleFunc("GET /api/marks.csv", s.handleMarksCSV)
	s.mux.HandleFunc("PUT /api/test", s.handlePutTest)
	s.mux.HandleFunc("PUT /api/evaluator", s.handlePutEvaluator)
	s.mux.HandleFunc("PUT /api/student", s.handlePutStudent)
	s.mux.HandleFunc("POST /api/booklet", s.handleUploadBooklet)
	s.mux.HandleFunc("POST /api/booklet/pages", s.handleAppendPages)
	s.mux.HandleFunc("PUT /api/page", s.handleSetPage)
	s.mux.HandleFunc("POST /api/withdraw", s.handleWithdraw)
	s.mux.HandleFunc("POST /api/assess", s.handleAssess)
	s.mux.HandleFunc("GET /scan/{booklet}/{page}", s.handleScan)
	s.mux.HandleFunc("GET /copy/{booklet}", s.handleCopy)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page in another tab cannot post to this tool: writes must come from its own origin.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, fmt.Errorf("requests from another site are refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

// ---------- reads ----------

type bookletView struct {
	marking.Booklet
	Roll         string   `json:"roll"`
	Name         string   `json:"name"`
	Attribution  []string `json:"attribution"` // per page: question ID, "none" or ""
	Unattributed []int    `json:"unattributed"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"dataFile": s.store.Path(), "scansDir": s.store.ScansDir(), "steps": marking.Steps,
		"kinds": marking.AnnotationKinds, "minQuestions": marking.MinQuestionsToJudge}
	s.store.Read(func(reg *marking.Register) {
		out["tests"], out["evaluators"], out["students"] = reg.Tests, reg.Evaluators, reg.Students
		bs := []bookletView{}
		for i := range reg.Booklets {
			b := &reg.Booklets[i]
			t, _ := reg.Test(b.TestID)
			st, _ := reg.Student(b.StudentID)
			v := bookletView{Booklet: *b, Roll: st.Roll, Name: st.Name, Attribution: []string{}, Unattributed: marking.Unattributed(t, b)}
			for p := range b.Pages {
				v.Attribution = append(v.Attribution, marking.Attribution(t, b, p+1))
			}
			bs = append(bs, v)
		}
		out["booklets"] = bs
	})
	writeJSON(w, http.StatusOK, out)
}

type testOverview struct {
	TestID       string         `json:"testId"`
	Code         string         `json:"code"`
	Name         string         `json:"name"`
	Booklets     int            `json:"booklets"`
	Complete     int            `json:"complete"`
	States       map[string]int `json:"states"`
	Unassigned   []string       `json:"unassigned"`   // question numbers with no first evaluator
	NoModerator  bool           `json:"noModerator"`  // double marking set but nobody can moderate
	Unattributed []string       `json:"unattributed"` // roll numbers with pages no question claims
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	out := []testOverview{}
	s.store.Read(func(reg *marking.Register) {
		for _, t := range reg.Tests {
			o := testOverview{TestID: t.ID, Code: t.Code, Name: t.Name, States: map[string]int{}, Unassigned: []string{}, Unattributed: []string{}}
			double := false
			for _, q := range t.Questions {
				if q.Evaluator == "" {
					o.Unassigned = append(o.Unassigned, q.No)
				}
				double = double || q.Second != ""
			}
			o.NoModerator = double && t.Moderator == ""
			for _, res := range reg.TestResults(t.ID) {
				o.Booklets++
				if res.Complete {
					o.Complete++
				}
				for _, a := range res.Answers {
					o.States[a.State]++
				}
				if len(res.Unattributed) > 0 {
					o.Unattributed = append(o.Unattributed, res.Roll)
				}
			}
			out = append(out, o)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request) {
	var out []marking.Task
	s.store.Read(func(reg *marking.Register) { out = reg.Queue(r.URL.Query().Get("evaluator")) })
	writeJSON(w, http.StatusOK, out)
}

type pageView struct {
	No     int    `json:"no"`
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// handleTask is what one evaluator sees for one answer. A second evaluator is
// not sent the first evaluator's marks or annotations: second marking is blind.
func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	bookletID, questionID, evaluatorID, role := q.Get("booklet"), q.Get("question"), q.Get("evaluator"), q.Get("role")
	var out map[string]any
	var err error
	s.store.Read(func(reg *marking.Register) {
		b, ok := reg.Booklet(bookletID)
		if !ok || b.Withdrawn != "" {
			err = fmt.Errorf("no live booklet %s", bookletID)
			return
		}
		t, _ := reg.Test(b.TestID)
		qq, ok := t.Question(questionID)
		if !ok {
			err = fmt.Errorf("that question is not on this test")
			return
		}
		assigned := map[string]string{marking.RoleFirst: qq.Evaluator, marking.RoleSecond: qq.Second, marking.RoleModerator: t.Moderator}[role]
		if assigned == "" || assigned != evaluatorID {
			err = fmt.Errorf("this answer is not assigned to you as the %s evaluator", role)
			return
		}
		st := reg.Status(t, b, qq)
		pages := []pageView{}
		for _, p := range st.Pages {
			pg := b.Pages[p-1]
			pages = append(pages, pageView{No: p, URL: fmt.Sprintf("/scan/%s/%d", b.ID, p), Width: pg.Width, Height: pg.Height})
		}
		st2, _ := reg.Student(b.StudentID)
		out = map[string]any{"testCode": t.Code, "testName": t.Name, "step": t.Step, "question": qq, "max": qq.Max(),
			"roll": st2.Roll, "pages": pages, "state": st.State, "why": st.Why, "role": role}
		if own, ok := reg.Current(b.ID, qq.ID, role); ok {
			out["own"] = own
		}
		if role == marking.RoleModerator {
			out["first"], out["second"], out["gap"], out["tolerance"] = st.First, st.Second, st.Gap, st.Tolerance
		}
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("test")
	out := map[string]any{}
	found := false
	s.store.Read(func(reg *marking.Register) {
		t, ok := reg.Test(id)
		if !ok {
			return
		}
		found = true
		out["test"], out["results"], out["drift"] = t, reg.TestResults(id), reg.EvaluatorDrift(id)
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no such test"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAnalytics(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("student")
	var out marking.Analytics
	found := false
	s.store.Read(func(reg *marking.Register) {
		if _, found = reg.Student(id); found {
			out = reg.StudentAnalytics(id)
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no such student"))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMarksCSV(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("test")
	var code string
	var err error
	var body []byte
	s.store.Read(func(reg *marking.Register) {
		t, ok := reg.Test(id)
		if !ok {
			err = fmt.Errorf("no such test")
			return
		}
		code = marking.Key(t.Code)
		var buf bytes.Buffer
		err = reg.WriteMarksCSV(&buf, id)
		body = buf.Bytes()
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The file is named by the test code, never by a student.
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="marks-%s.csv"`, code))
	w.Write(body)
}

// ---------- writes ----------

func (s *Server) handlePutTest(w http.ResponseWriter, r *http.Request) {
	var in marking.Test
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out marking.Test
	var warnings []string
	err := s.store.Write(func(reg *marking.Register) error {
		var err error
		out, warnings, err = reg.PutTest(in, newID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"test": out, "warnings": warnings})
}

func (s *Server) handlePutEvaluator(w http.ResponseWriter, r *http.Request) {
	var in marking.Evaluator
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out marking.Evaluator
	err := s.store.Write(func(reg *marking.Register) error {
		var err error
		out, err = reg.PutEvaluator(in, newID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePutStudent(w http.ResponseWriter, r *http.Request) {
	var in marking.Student
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out marking.Student
	err := s.store.Write(func(reg *marking.Register) error {
		var err error
		out, err = reg.PutStudent(in, newID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUploadBooklet(w http.ResponseWriter, r *http.Request) {
	id := newID()
	fields, pages, err := s.receivePages(w, r, id, 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	b := marking.Booklet{ID: id, TestID: fields["test"], StudentID: fields["student"], Pages: pages, Uploaded: now()}
	if err := s.store.Write(func(reg *marking.Register) error { return reg.AddBooklet(b) }); err != nil {
		s.discard(id, pages)
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookletId": id, "pages": len(pages)})
}

func (s *Server) handleAppendPages(w http.ResponseWriter, r *http.Request) {
	bookletID := r.URL.Query().Get("booklet")
	have := -1
	s.store.Read(func(reg *marking.Register) {
		if b, ok := reg.Booklet(bookletID); ok && b.Withdrawn == "" {
			have = len(b.Pages)
		}
	})
	if have < 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("no live booklet %s", bookletID))
		return
	}
	_, pages, err := s.receivePages(w, r, bookletID, have)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *marking.Register) error {
		b, _ := reg.Booklet(bookletID)
		if len(b.Pages) != have {
			return fmt.Errorf("pages were added to this booklet at the same time: reload and try again")
		}
		return reg.AppendPages(bookletID, pages)
	}); err != nil {
		s.discard(bookletID, pages)
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookletId": bookletID, "added": len(pages)})
}

type pageSet struct {
	Booklet string `json:"booklet"`
	Page    int    `json:"page"`
	Set     string `json:"set"`
}

func (s *Server) handleSetPage(w http.ResponseWriter, r *http.Request) {
	var in pageSet
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var warnings []string
	err := s.store.Write(func(reg *marking.Register) error {
		var err error
		warnings, err = reg.SetPage(in.Booklet, in.Page, in.Set)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"warnings": warnings})
}

func (s *Server) handleWithdraw(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Booklet string `json:"booklet"`
		Reason  string `json:"reason"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *marking.Register) error { return reg.Withdraw(in.Booklet, in.Reason) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawn": in.Booklet})
}

func (s *Server) handleAssess(w http.ResponseWriter, r *http.Request) {
	var in marking.Submission
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out marking.Entry
	err := s.store.Write(func(reg *marking.Register) error {
		var err error
		out, err = reg.Record(in, now())
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
