// Package api parle à l'API CorceLink v1 : clé en en-tête, clé d'idempotence sur chaque écriture (la même pour ses
// nouveaux essais), nouvel essai sur 429 et 503 selon Retry-After, erreurs au format problem+json.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultEndpoint est l'adresse de l'API en production.
const DefaultEndpoint = "https://api.corcelink.fr/v1"

// Client de l'API.
type Client struct {
	Endpoint  string
	APIKey    string
	Lang      string
	UserAgent string
	HTTP      *http.Client
	Retries   int
	Sleep     func(time.Duration)
	// Debug reçoit une ligne par requête (méthode, adresse, code, identifiant de la requête), jamais la clé.
	Debug func(string)
}

// New prépare un client.
func New(endpoint, apiKey, lang, userAgent string) *Client {
	if endpoint == "" {
		endpoint = DefaultEndpoint
	}
	return &Client{Endpoint: strings.TrimRight(endpoint, "/"), APIKey: apiKey, Lang: lang, UserAgent: userAgent,
		HTTP: &http.Client{Timeout: 90 * time.Second, CheckRedirect: NoRedirect}, Retries: 8, Sleep: time.Sleep}
}

// NoRedirect : une redirection n'est jamais suivie (API 1.42.1). Suivre un 302 ou un 303 changerait un POST en GET sur
// une autre adresse : la réponse reçue n'est plus celle de la requête. Do la rend en erreur unexpected_redirect.
func NoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// Request : une requête vers un chemin de l'API (/cloud/instances…).
type Request struct {
	Method  string
	Path    string
	Query   url.Values
	Header  http.Header
	Body    []byte
	Retries *int
}

// Response : la réponse brute.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// FieldError est une erreur de champ (422).
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error est une réponse d'erreur de l'API (problem+json).
type Error struct {
	Status    int          `json:"status"`
	Code      string       `json:"code"`
	Title     string       `json:"title"`
	Detail    string       `json:"detail"`
	Type      string       `json:"type"`
	RequestID string       `json:"request_id"`
	Errors    []FieldError `json:"errors"`
}

func (e *Error) Error() string {
	msg := e.Detail
	if msg == "" {
		msg = e.Title
	}
	return fmt.Sprintf("%d %s : %s", e.Status, e.Code, msg)
}

func idempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "cli-" + hex.EncodeToString(b)
}

// Do envoie la requête. Les écritures portent une clé d'idempotence (celle donnée, sinon une nouvelle), la même pour
// chaque nouvel essai : une création n'est jamais faite deux fois. Une réponse 4xx ou 5xx devient une *Error.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	u := c.Endpoint + r.Path
	if len(r.Query) > 0 {
		u += "?" + r.Query.Encode()
	}
	write := r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut || r.Method == http.MethodDelete
	key := ""
	if r.Header != nil {
		key = r.Header.Get("Idempotency-Key")
	}
	if write && key == "" && r.Method != http.MethodDelete {
		key = idempotencyKey()
	}
	retries := c.Retries
	if r.Retries != nil {
		retries = *r.Retries
	}
	for attempt := 0; ; attempt++ {
		var body io.Reader
		if r.Body != nil {
			body = bytes.NewReader(r.Body)
		}
		req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
		if err != nil {
			return nil, err
		}
		for k, vs := range r.Header {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.UserAgent)
		if c.Lang != "" {
			req.Header.Set("Accept-Language", c.Lang)
		}
		if r.Body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		start := time.Now()
		res, err := c.HTTP.Do(req)
		if err != nil {
			if c.Debug != nil {
				c.Debug(fmt.Sprintf("%s %s → %v", r.Method, u, err))
			}
			return nil, err
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		if c.Debug != nil {
			c.Debug(fmt.Sprintf("%s %s → %d (%s, %s)", r.Method, u, res.StatusCode, time.Since(start).Round(time.Millisecond), res.Header.Get("X-Request-Id")))
		}
		if (res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable) && attempt < retries {
			wait := 2 * time.Second << uint(min(attempt, 5))
			if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
				wait = time.Duration(s) * time.Second
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if c.Debug != nil {
				c.Debug(fmt.Sprintf("nouvel essai dans %s", wait))
			}
			c.Sleep(wait)
			continue
		}
		out := &Response{Status: res.StatusCode, Header: res.Header, Body: b}
		if res.StatusCode >= 300 && res.StatusCode < 400 && res.StatusCode != http.StatusNotModified {
			// 1.42.1 : l'API ne redirige jamais (304 n'est pas une redirection) ; une redirection vient d'une mauvaise
			// adresse (endpoint) ou d'un relais
			detail := fmt.Sprintf("redirection vers %q non suivie : vérifiez l’adresse de l’API (%s)", res.Header.Get("Location"), c.Endpoint)
			if c.Lang == "en" {
				detail = fmt.Sprintf("redirect to %q not followed: check the API address (%s)", res.Header.Get("Location"), c.Endpoint)
			}
			return out, &Error{Status: res.StatusCode, Code: "unexpected_redirect", Detail: detail, RequestID: res.Header.Get("X-Request-Id")}
		}
		if res.StatusCode >= 400 {
			e := &Error{}
			if json.Unmarshal(b, e) != nil || e.Code == "" {
				e = &Error{Code: strings.ReplaceAll(strings.ToLower(http.StatusText(res.StatusCode)), " ", "_"), Detail: strings.TrimSpace(string(b))}
			}
			e.Status = res.StatusCode
			if e.RequestID == "" {
				e.RequestID = res.Header.Get("X-Request-Id")
			}
			return out, e
		}
		return out, nil
	}
}
