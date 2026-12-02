package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// journal compte les requêtes reçues par le faux serveur (méthode et chemin).
type journal struct {
	mu   sync.Mutex
	seen []string
}

func (j *journal) add(r *http.Request) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.seen = append(j.seen, r.Method+" "+r.URL.Path)
}

func (j *journal) list() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]string(nil), j.seen...)
}

// API 1.42.1 : un 202 avec Location se lit tel quel (corps de l'opération), sans requête vers Location.
func TestDoReads202WithoutFollowingLocation(t *testing.T) {
	j := &journal{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		j.add(r)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/compute/vps" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		w.Header().Set("Location", "/v1/operations/op-7E57A1B2C3D4E5F6G7")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"id":"op-7E57A1B2C3D4E5F6G7","type":"vps.order","status":"running"}`)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "cle-essai", "fr", "test")
	res, err := c.Do(context.Background(), Request{Method: http.MethodPost, Path: "/compute/vps", Body: []byte(`{"product":"vps-start"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusAccepted || !strings.Contains(string(res.Body), `"id":"op-7E57A1B2C3D4E5F6G7"`) {
		t.Fatalf("réponse %d %s", res.Status, res.Body)
	}
	if got := j.list(); len(got) != 1 || got[0] != "POST /v1/compute/vps" {
		t.Fatalf("requêtes reçues : %v (une seule attendue, jamais vers Location)", got)
	}
}

// Une redirection n'est jamais suivie : ni un 302 ou un 303 (POST changé en GET, comme l'API jusqu'à la 3.67.0), ni un
// 301, 307 ou 308. Elle devient l'erreur unexpected_redirect, avec l'adresse proposée et celle de l'API.
func TestDoRefusesRedirects(t *testing.T) {
	for _, st := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			j := &journal{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				j.add(r)
				if r.URL.Path == "/v1/operations/op-7E57A1B2C3D4E5F6G7" {
					_, _ = io.WriteString(w, `{"id":"op-7E57A1B2C3D4E5F6G7","status":"running"}`)
					return
				}
				w.Header().Set("Location", "/v1/operations/op-7E57A1B2C3D4E5F6G7")
				w.Header().Set("X-Request-Id", "req-01JZ0000000000AB")
				w.WriteHeader(st)
			}))
			c := New(srv.URL+"/v1", "cle-essai", "fr", "test")
			var body []byte
			if method == http.MethodPost {
				body = []byte(`{"product":"vps-start"}`)
			}
			_, err := c.Do(context.Background(), Request{Method: method, Path: "/compute/vps", Body: body})
			var e *Error
			if !errors.As(err, &e) || e.Code != "unexpected_redirect" || e.Status != st || e.RequestID != "req-01JZ0000000000AB" ||
				!strings.Contains(e.Detail, `"/v1/operations/op-7E57A1B2C3D4E5F6G7"`) || !strings.Contains(e.Detail, srv.URL+"/v1") {
				t.Fatalf("%d %s : erreur %#v", st, method, err)
			}
			if got := j.list(); len(got) != 1 || got[0] != method+" /v1/compute/vps" {
				t.Fatalf("%d %s : requêtes reçues %v (la redirection ne doit pas être suivie)", st, method, got)
			}
			srv.Close()
		}
	}
}

func TestDoRedirectMessageInEnglish(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://api.corcelink.example/v1/compute/vps")
		w.WriteHeader(http.StatusMovedPermanently)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "cle-essai", "en", "test")
	_, err := c.Do(context.Background(), Request{Method: http.MethodGet, Path: "/compute/vps"})
	var e *Error
	if !errors.As(err, &e) || !strings.HasPrefix(e.Detail, `redirect to "https://api.corcelink.example/v1/compute/vps" not followed: check the API address`) {
		t.Fatalf("erreur %#v", err)
	}
}

// 304 (If-None-Match) n'est pas une redirection : réponse rendue telle quelle, sans erreur.
func TestDoNotModifiedIsNotARedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"a41f0c"`)
		w.WriteHeader(http.StatusNotModified)
	}))
	defer srv.Close()
	res, err := New(srv.URL+"/v1", "cle-essai", "fr", "test").Do(context.Background(), Request{Method: http.MethodGet, Path: "/cloud/instances/ins-7e4a987e"})
	if err != nil || res.Status != http.StatusNotModified {
		t.Fatalf("%v %v", res, err)
	}
}
