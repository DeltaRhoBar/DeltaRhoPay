package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSender answers POST /jobs with a job id and GET /jobs/j1 with the given job JSON.
func fakeSender(job string, polls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"jobId":"j1"}`)
			return
		}
		polls.Add(1)
		fmt.Fprintf(w, `{"id":"j1","job":%s}`, job)
	}))
}

func TestSubmitJob(t *testing.T) {
	pollInterval, pollDeadline = 10*time.Millisecond, 200*time.Millisecond
	msgs := []message{{Number: "+49151", Message: "hello there"}}
	for _, c := range []struct {
		name, job string
		code      int
		body      string
	}{
		{"qr", `{"status":"loginRequired","loginQrCode":"QR"}`, 200, `"qr":"QR"`},
		{"failed", `{"status":"failed","error":"boom"}`, 502, "boom"},
		{"already logged in", `{"status":"success"}`, 200, `"qr":""`},
		{"stuck in queue", `{"status":"queued"}`, 200, `"qr":""`},
	} {
		var polls atomic.Int32
		s := fakeSender(c.job, &polls)
		w := httptest.NewRecorder()
		submitJob(context.Background(), w, s.URL, msgs)
		s.Close()
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s: got %d %q", c.name, w.Code, w.Body.String())
		}
	}

	// client disconnects: submitJob returns and stops polling
	var polls atomic.Int32
	s := fakeSender(`{"status":"queued"}`, &polls)
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	start := time.Now()
	submitJob(ctx, w, s.URL, msgs)
	if time.Since(start) > 150*time.Millisecond {
		t.Errorf("cancel: did not return promptly")
	}
	n := polls.Load()
	time.Sleep(50 * time.Millisecond)
	if polls.Load() != n || w.Body.Len() != 0 {
		t.Errorf("cancel: kept polling or wrote %q", w.Body.String())
	}
}
