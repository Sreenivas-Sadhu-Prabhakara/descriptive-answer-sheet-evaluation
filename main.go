// Command descriptive-answer-sheet-evaluation runs the marking workflow for
// handwritten descriptive answers at a coaching centre: a rubric and model
// answer per question, scanned booklets split into questions by a page
// template, assigned evaluators who annotate and mark per criterion, blind
// second marking with moderation of outliers, an annotated copy for each
// student and topic-wise weakness analytics.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a web interface on the loopback address, keeps everything in one JSON
// file and a folder of page images on the same machine, and makes no outbound
// network connection of any kind.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

//go:embed templates
var templateFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./descriptive-answer-sheet-evaluation-data.json", "path to the local data file; page images go in a folder beside it")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("descriptive-answer-sheet-evaluation: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	handler, err := NewServer(store, ui)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute, // a booklet of scans is a large upload
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("Descriptive answer-sheet evaluation")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  scans     %s", store.ScansDir())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
