package accounts

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGetBackupKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/backup-key" || r.Header.Get("Authorization") != "Bearer T" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"key_id":"k1","wrapped_key":"AQID","kdf_salt":"BAUG"}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	k, err := c.GetBackupKey("T")
	if err != nil || k == nil || k.KeyID != "k1" || !bytes.Equal(k.Wrapped, []byte{1, 2, 3}) || !bytes.Equal(k.Salt, []byte{4, 5, 6}) {
		t.Fatalf("got %#v %v", k, err)
	}
}

func TestGetBackupKeyNone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"error":{"code":"no_key"}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	k, err := c.GetBackupKey("T")
	if k != nil || err != nil {
		t.Fatalf("got %#v %v", k, err)
	}
}

func TestPutBackupKeyCreated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "PUT" || r.URL.Path != "/v1/backup-key" || string(b) != `{"kdf_salt":"BAUG","wrapped_key":"AQID"}` {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(201)
		w.Write([]byte(`{"key_id":"k9"}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	k, err := c.PutBackupKey("T", []byte{1, 2, 3}, []byte{4, 5, 6})
	if err != nil || k.KeyID != "k9" || !bytes.Equal(k.Wrapped, []byte{1, 2, 3}) || !bytes.Equal(k.Salt, []byte{4, 5, 6}) {
		t.Fatalf("got %#v %v", k, err)
	}
}

func TestPutBackupKeyAdoptsWinner(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(409)
		w.Write([]byte(`{"error":{"code":"key_exists"},"key_id":"w","wrapped_key":"CQgH","kdf_salt":"AAEC"}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	k, err := c.PutBackupKey("T", []byte{1}, []byte{2})
	if err != nil || k.KeyID != "w" || !bytes.Equal(k.Wrapped, []byte{9, 8, 7}) || !bytes.Equal(k.Salt, []byte{0, 1, 2}) {
		t.Fatalf("got %#v %v", k, err)
	}
}

func TestUploadBackup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "PUT" || r.URL.Path != "/v1/backups/m1" || r.Header.Get("x-key-id") != "k" ||
			r.Header.Get("x-label") != "Leni's Mac" || r.Header.Get("Authorization") != "Bearer T" || string(b) != "blob" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(202)
		w.Write([]byte(`{"generation":3}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	g, err := c.UploadBackup("T", "m1", "k", "Leni's Mac", []byte("blob"))
	if err != nil || g != 3 {
		t.Fatalf("got %d %v", g, err)
	}
}

func TestUploadBackupNonASCIILabel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, c := range r.Header.Get("x-label") {
			if c > 126 {
				w.WriteHeader(400)
				return
			}
		}
		w.WriteHeader(202)
		w.Write([]byte(`{"generation":1}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.UploadBackup("T", "m1", "k", "Léni’s Mac\n", []byte("x")); err != nil {
		t.Fatal(err)
	}
}

func TestUploadBackupKeyMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(409)
		w.Write([]byte(`{"error":{"code":"key_mismatch"}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.UploadBackup("T", "m1", "k", "l", []byte("x"))
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "key_mismatch" {
		t.Fatalf("got %#v", err)
	}
}

func TestListBackups(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/backups" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"backups":[{"machine":"m1","label":"Mac","size":10,"generation":2,"stale":true,"created_at":"2026-12-01T10:00:00Z"}]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	l, err := c.ListBackups("T")
	if err != nil || len(l) != 1 || l[0].Machine != "m1" || l[0].Label != "Mac" || l[0].Size != 10 || l[0].Generation != 2 || !l[0].Stale || l[0].CreatedAt.Year() != 2026 {
		t.Fatalf("got %#v %v", l, err)
	}
}

func TestDownloadBackup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/backups/m1" || r.URL.Query().Get("gen") != "2" || r.Header.Get("Authorization") != "Bearer T" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("x-key-id", "k")
		w.Header().Set("x-label", "Mac")
		w.Header().Set("x-stale", "true")
		w.Write([]byte("blobdata"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	b, kid, label, stale, err := c.DownloadBackup("T", "m1", "2")
	if err != nil || string(b) != "blobdata" || kid != "k" || label != "Mac" || !stale {
		t.Fatalf("got %q %q %q %v %v", b, kid, label, stale, err)
	}
}

func TestDownloadBackupNoGenAndError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(404)
		w.Write([]byte(`{"error":{"code":"not_found"}}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	_, _, _, _, err := c.DownloadBackup("T", "m1", "")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 404 {
		t.Fatalf("got %#v", err)
	}
}

func TestDownloadBackupOverCapErrors(t *testing.T) {
	old := maxBackupBody
	maxBackupBody = 16
	defer func() { maxBackupBody = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte("x"), 17))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	b, _, _, _, err := c.DownloadBackup("T", "m1", "")
	if err == nil || b != nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("got %q %v", b, err)
	}
}

func TestDownloadBackupAtCapOK(t *testing.T) {
	old := maxBackupBody
	maxBackupBody = 16
	defer func() { maxBackupBody = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte("x"), 16))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	b, _, _, _, err := c.DownloadBackup("T", "m1", "")
	if err != nil || len(b) != 16 {
		t.Fatalf("got %d %v", len(b), err)
	}
}

func TestJSONCallsOverCapError(t *testing.T) {
	old := maxJSONBody
	maxJSONBody = 16
	defer func() { maxJSONBody = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"key_id":"k1","wrapped_key":"AQID","kdf_salt":"BAUG","backups":[]}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	if k, err := c.GetBackupKey("T"); err == nil || k != nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("GetBackupKey: %#v %v", k, err)
	}
	if l, err := c.ListBackups("T"); err == nil || l != nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("ListBackups: %#v %v", l, err)
	}
}
