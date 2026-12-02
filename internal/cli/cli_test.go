package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testKey = "clk_test_9f2c4e7a1b3d5f60"

type result struct {
	code           int
	stdout, stderr string
}

type runOpts struct {
	env       map[string]string
	stdin     string
	stdinTTY  bool
	stdoutTTY bool
	secret    string
}

func run(t *testing.T, o runOpts, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	env := map[string]string{"LANG": "fr_FR.UTF-8"}
	for k, v := range o.env {
		env[k] = v
	}
	code := Main(args, Options{
		Version: "0.0.0-test", Stdin: strings.NewReader(o.stdin), Stdout: &out, Stderr: &errb,
		Env:      func(k string) string { return env[k] },
		StdinTTY: o.stdinTTY, StdoutTTY: o.stdoutTTY,
		ReadSecret: func() (string, error) { return o.secret, nil },
		Sleep:      func(time.Duration) {}, Poll: time.Millisecond,
	})
	return result{code, out.String(), errb.String()}
}

// fake : une API minimale, qui note chaque requête reçue.
type fake struct {
	mu       sync.Mutex
	srv      *httptest.Server
	requests []*recorded
	handle   func(w http.ResponseWriter, r *http.Request, body []byte)
}

type recorded struct {
	method, path, query string
	header              http.Header
	body                string
}

func newFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request, body []byte)) *fake {
	f := &fake{handle: h}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, &recorded{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), string(b)})
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"status":401,"code":"unauthorized","title":"Clé refusée","request_id":"req-1"}`)
			return
		}
		f.handle(w, r, b)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) env(t *testing.T) map[string]string {
	return map[string]string{"CORCELINK_API_ENDPOINT": f.srv.URL + "/v1", "CORCELINK_API_KEY": testKey, "CORCELINK_CONFIG": filepath.Join(t.TempDir(), "config.json")}
}

func jsonReply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", "req-test")
	w.WriteHeader(status)
	fmt.Fprint(w, body)
}

func TestModeleEtArbre(t *testing.T) {
	r := run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}})
	for _, want := range []string{"Ligne de commande de CorceLink", "cloud", "vps", "network", "login", "completion"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("aide générale sans %q :\n%s", want, r.stdout)
		}
	}
	if r.code != 0 {
		t.Fatalf("code %d", r.code)
	}
	r = run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}}, "--lang", "en", "cloud", "instances", "create", "--help")
	if r.code != 0 || !strings.Contains(r.stdout, "Create cloud instance") || !strings.Contains(r.stdout, "--project-id <text>") || !strings.Contains(r.stdout, "required") ||
		!strings.Contains(r.stdout, "--private-network.id") || strings.Contains(r.stdout, "Système du catalogue") {
		t.Fatalf("aide anglaise :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}}, "cloud", "instances", "create", "-h")
	if !strings.Contains(r.stdout, "Créer une instance") || !strings.Contains(r.stdout, "Permission : cloud:write") || !strings.Contains(r.stdout, "obligatoire") ||
		!strings.Contains(r.stdout, "corcelink cloud instances create --project-id prj-4c1e9a20 --name app --type e1-2 --image debian-13 --ssh-key-ids sshk-12 --wait") {
		t.Fatalf("aide française :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}}, "cloud", "instances")
	if r.code != exitUsage || !strings.Contains(r.stdout, "list") || !strings.Contains(r.stdout, "start <instance_id>") {
		t.Fatalf("groupe sans action : %d\n%s", r.code, r.stdout)
	}
	r = run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}}, "cloud", "instnces", "list")
	if r.code != exitUsage || !strings.Contains(r.stderr, "commande inconnue : cloud instnces") || !strings.Contains(r.stderr, "corcelink cloud instances") {
		t.Fatalf("commande inconnue : %d %s", r.code, r.stderr)
	}
	r = run(t, runOpts{env: map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}}, "version")
	if !strings.Contains(r.stdout, "corcelink 0.0.0-test (API ") {
		t.Fatalf("version : %s", r.stdout)
	}
}

func TestCorpsEtOptions(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		jsonReply(w, 202, `{"id":"ins-7e4a987e","name":"web-1","status":"creating","busy":true}`)
	})
	dir := t.TempDir()
	vols := filepath.Join(dir, "volumes.json")
	os.WriteFile(vols, []byte(`[{"name":"donnees","size_gb":50}]`), 0o644)
	r := run(t, runOpts{env: f.env(t)}, "cloud", "instances", "create", "--project-id", "prj-4c1e9a20", "--name=web-1", "--type", "e1-2", "--image", "debian-13",
		"--ssh-key-ids", "sshk-1,sshk-2", "--ssh-key-ids", "sshk-3", "--private-network.id", "pn-4f2a9c1e", "--private-network.ip", "10.30.0.11",
		"--tags", "env=prod,role=web", "--tags", "note=a,b", "--protected", "--interruptible=false", "--volumes", "@"+vols, "--ipv4", "null", "--placement-group-id", "pg-3b7e1d52")
	if r.code != 0 {
		t.Fatalf("code %d : %s", r.code, r.stderr)
	}
	req := f.requests[0]
	want := `{"project_id":"prj-4c1e9a20","name":"web-1","type":"e1-2","image":"debian-13","ssh_key_ids":["sshk-1","sshk-2","sshk-3"],"private_network":{"id":"pn-4f2a9c1e","ip":"10.30.0.11"},` +
		`"tags":{"env":"prod","role":"web","note":"a,b"},"protected":true,"interruptible":false,"volumes":[{"name":"donnees","size_gb":50}],"ipv4":null,"placement_group_id":"pg-3b7e1d52"}`
	if req.method != "POST" || req.path != "/v1/cloud/instances" || req.body != want {
		t.Fatalf("requête :\n%s %s\n%s\nattendu :\n%s", req.method, req.path, req.body, want)
	}
	if req.header.Get("Idempotency-Key") == "" || req.header.Get("Accept-Language") != "fr" || !strings.HasPrefix(req.header.Get("User-Agent"), "corcelink-cli/0.0.0-test") {
		t.Fatalf("en-têtes : %v", req.header)
	}
	// --data et options mêlées ; option de requête ; argument du chemin échappé
	r = run(t, runOpts{env: f.env(t), stdin: `{"name":"de-data","tags":{"a":"1"}}`}, "network", "private-networks", "update", "pn-4f2a9c1e", "-d", "-", "--name", "par-option", "--if-match", `"v3"`)
	if len(f.requests) < 2 {
		t.Fatalf("PATCH non envoyé : %d %s", r.code, r.stderr)
	}
	req = f.requests[1]
	if r.code != 0 || req.method != "PATCH" || req.body != `{"name":"par-option","tags":{"a":"1"}}` || req.header.Get("If-Match") != `"v3"` {
		t.Fatalf("PATCH : %d %s %s %v", r.code, r.stderr, req.body, req.header)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "list", "--status", "running", "--tag", "env=prod", "--project-id", "prj 1")
	req = f.requests[2]
	if req.query != "project_id=prj+1&status=running&tag=env%3Dprod" {
		t.Fatalf("requête : %s", req.query)
	}
	run(t, runOpts{env: f.env(t)}, "cloud", "instances", "get", "ins/../x")
	if f.requests[3].path != "/v1/cloud/instances/ins%2F..%2Fx" && f.requests[3].path != "/v1/cloud/instances/ins/../x" {
		t.Fatalf("chemin : %s", f.requests[3].path)
	}
	// Erreurs d'usage : aucune requête
	n := len(f.requests)
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"cloud", "volumes", "create", "--size-gb", "beaucoup"}, "--size-gb : nombre entier attendu"},
		{[]string{"cloud", "instances", "create", "--protected=peut-etre"}, "--protected : oui ou non"},
		{[]string{"cloud", "instances", "create", "--tags", "sans-egal"}, "--tags : clé=valeur attendu"},
		{[]string{"cloud", "instances", "create", "--volumes", "[{"}, "--volumes : JSON invalide"},
		{[]string{"cloud", "instances", "create", "--nmae", "x"}, "Vouliez-vous dire : --name"},
		{[]string{"cloud", "instances", "get"}, "argument manquant : <instance_id>"},
		{[]string{"cloud", "instances", "get", "a", "b"}, "trop d’arguments : b"},
		{[]string{"cloud", "instances", "list", "--wait"}, "--wait : cette commande n’a rien à attendre"},
		{[]string{"cloud", "instances", "list", "-o", "yaml"}, "--output : table, json ou id"},
		{[]string{"cloud", "instances", "create", "--data", "[1]"}, "--data : un objet JSON est attendu"},
	} {
		r := run(t, runOpts{env: f.env(t)}, c.args...)
		if r.code != exitUsage || !strings.Contains(r.stderr, c.msg) {
			t.Fatalf("%v : %d %q", c.args, r.code, r.stderr)
		}
	}
	if len(f.requests) != n {
		t.Fatalf("requête envoyée malgré une erreur d’usage")
	}
}

func TestNouvelEssaiEtIdempotence(t *testing.T) {
	calls := 0
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		calls++
		if calls <= 2 {
			w.Header().Set("Retry-After", "3")
			jsonReply(w, 503, `{"status":503,"code":"cloud_capacity_soon","title":"Place bientôt libre"}`)
			return
		}
		jsonReply(w, 201, `{"id":"prj-1","name":"site"}`)
	})
	r := run(t, runOpts{env: f.env(t)}, "cloud", "projects", "create", "--name", "site", "-o", "id")
	if r.code != 0 || strings.TrimSpace(r.stdout) != "prj-1" || len(f.requests) != 3 {
		t.Fatalf("%d %q %q %d", r.code, r.stdout, r.stderr, len(f.requests))
	}
	k := f.requests[0].header.Get("Idempotency-Key")
	if k == "" || f.requests[1].header.Get("Idempotency-Key") != k || f.requests[2].header.Get("Idempotency-Key") != k {
		t.Fatalf("clé d’idempotence différente d’un essai à l’autre")
	}
}

func TestSorties(t *testing.T) {
	list := `{"data":[{"id":"ins-1","name":"web-1","status":"running","type":"e1-2","zone":"fr-lys-1","ipv4":["198.51.100.21"],"protected":true,"tags":{"env":"prod"},"created_at":"2026-11-24T10:00:00Z"},` +
		`{"id":"ins-2","name":"web-2","status":"stopped","type":"e1-4","zone":"fr-lys-1","ipv4":[],"protected":false,"tags":{},"created_at":"2026-11-24T11:00:00Z"}],"has_more":true,"next_cursor":"c2"}`
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch {
		case r.URL.Path == "/v1/cloud/instances":
			jsonReply(w, 200, list)
		case r.URL.Path == "/v1/cloud/volumes" && r.URL.Query().Get("cursor") == "":
			jsonReply(w, 200, `{"data":[{"id":"vol-1","name":"a","size_gb":10,"status":"available"}],"has_more":true,"next_cursor":"p2"}`)
		case r.URL.Path == "/v1/cloud/volumes":
			jsonReply(w, 200, `{"data":[{"id":"vol-2","name":"b","size_gb":20,"status":"attached"}],"has_more":false,"next_cursor":null}`)
		default:
			jsonReply(w, 200, `{"id":"ins-1","name":"web-1","ipv6":{"prefix":"2001:db8:ac4::/64"},"private_networks":[{"id":"pn-1","address":"10.30.0.11"}],"protected":false,"operation":null}`)
		}
	})
	r := run(t, runOpts{env: f.env(t)}, "cloud", "instances", "list")
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "ID     NAME   STATUS   TYPE  ZONE      IPV4") || !strings.Contains(lines[1], "198.51.100.21") || !strings.Contains(lines[2], " -  ") {
		t.Fatalf("tableau :\n%s", r.stdout)
	}
	if !strings.Contains(r.stderr, "--all pour tout lire, ou --cursor c2") {
		t.Fatalf("pages : %s", r.stderr)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "list", "--fields", "id,protected,tags.env")
	if !strings.Contains(r.stdout, "ID     PROTECTED  TAGS.ENV\nins-1  oui        prod\nins-2  non        -") {
		t.Fatalf("--fields :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "list", "-o", "id")
	if r.stdout != "ins-1\nins-2\n" {
		t.Fatalf("-o id : %q", r.stdout)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "list", "-o", "json")
	var v map[string]any
	if json.Unmarshal([]byte(r.stdout), &v) != nil || !strings.HasPrefix(r.stdout, "{\n  \"data\": [\n    {\n      \"id\": \"ins-1\",\n      \"name\": \"web-1\"") {
		t.Fatalf("-o json (ordre de l’API) :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "get", "ins-1")
	if !strings.Contains(r.stdout, "ipv6.prefix                  2001:db8:ac4::/64\n") || !strings.Contains(r.stdout, "private_networks[0].address  10.30.0.11\n") {
		t.Fatalf("fiche :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: f.env(t)}, "--lang", "en", "cloud", "instances", "get", "ins-1")
	if !strings.Contains(r.stdout, "protected                    no") {
		t.Fatalf("fiche en anglais :\n%s", r.stdout)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "volumes", "list", "--all", "-o", "id")
	if r.stdout != "vol-1\nvol-2\n" || f.requests[len(f.requests)-1].query != "cursor=p2&limit=100" {
		t.Fatalf("--all : %q %s", r.stdout, f.requests[len(f.requests)-1].query)
	}
}

func TestErreurs(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.URL.Path == "/v1/cloud/instances/ins-0" {
			jsonReply(w, 404, `{"type":"https://docs.corcelink.fr/api/erreurs/#not_found","status":404,"code":"not_found","title":"Introuvable","detail":"Rien à cette adresse.","request_id":"req-404"}`)
			return
		}
		jsonReply(w, 422, `{"type":"https://docs.corcelink.fr/api/erreurs/#validation_failed","status":422,"code":"validation_failed","title":"Requête invalide","detail":"Le détail figure dans errors.",`+
			`"request_id":"req-422","errors":[{"field":"name","code":"required","message":"Champ obligatoire."},{"field":"private_network.id","code":"not_found","message":"Réseau introuvable."}]}`)
	})
	r := run(t, runOpts{env: f.env(t)}, "cloud", "instances", "create", "--type", "e1-2")
	for _, want := range []string{"Erreur de l’API : 422 validation_failed : Le détail figure dans errors.", "  - name (--name) : required, Champ obligatoire.",
		"  - private_network.id (--private-network.id) : not_found", "requête req-422, à citer au support", "voir https://docs.corcelink.fr/api/erreurs/#validation_failed"} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("erreur 422 sans %q :\n%s", want, r.stderr)
		}
	}
	if r.code != exitError {
		t.Fatalf("code %d", r.code)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "get", "ins-0")
	if r.code != exitNotFound || !strings.Contains(r.stderr, "404 not_found : Rien à cette adresse.") {
		t.Fatalf("404 : %d %s", r.code, r.stderr)
	}
	env := f.env(t)
	env["CORCELINK_API_ENDPOINT"] = "http://127.0.0.1:1/v1"
	r = run(t, runOpts{env: env}, "cloud", "projects", "list")
	if r.code != exitError || !strings.Contains(r.stderr, "L’API ne répond pas (http://127.0.0.1:1/v1)") {
		t.Fatalf("réseau : %d %s", r.code, r.stderr)
	}
	env = f.env(t)
	delete(env, "CORCELINK_API_KEY")
	r = run(t, runOpts{env: env}, "cloud", "projects", "list")
	if r.code != exitError || !strings.Contains(r.stderr, "Aucune clé d’API : lancez « corcelink login »") || len(f.requests) != 2 {
		t.Fatalf("sans clé : %d %s", r.code, r.stderr)
	}
}

func TestAttente(t *testing.T) {
	polls := map[string]int{}
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		polls[r.Method+" "+r.URL.Path]++
		n := polls[r.Method+" "+r.URL.Path]
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/network/private-networks":
			jsonReply(w, 202, `{"id":"op-1","type":"private_network.create","status":"pending","resource":{"type":"private_network","id":"pn-9"}}`)
		case "GET /v1/operations/op-1":
			st := map[bool]string{true: "running", false: "succeeded"}[n < 3]
			jsonReply(w, 200, `{"id":"op-1","type":"private_network.create","status":"`+st+`","resource":{"type":"private_network","id":"pn-9"}}`)
		case "POST /v1/compute/vps/vps-7c2e4a91/reinstall":
			jsonReply(w, 202, `{"id":"op-2","type":"vps.reinstall","status":"pending"}`)
		case "GET /v1/operations/op-2":
			jsonReply(w, 200, `{"id":"op-2","type":"vps.reinstall","status":"failed","error":{"code":"vps_unreachable","detail":"Nœud injoignable."}}`)
		case "POST /v1/cloud/instances":
			jsonReply(w, 202, `{"id":"ins-5","status":"creating","busy":true}`)
		case "GET /v1/cloud/instances/ins-5":
			switch {
			case polls["DELETE /v1/cloud/instances/ins-5"] > 0 && n < 5:
				jsonReply(w, 200, `{"id":"ins-5","status":"deleting","busy":true}`)
			case polls["DELETE /v1/cloud/instances/ins-5"] > 0:
				jsonReply(w, 404, `{"status":404,"code":"not_found","title":"Introuvable"}`)
			case n < 2:
				jsonReply(w, 200, `{"id":"ins-5","status":"creating","busy":true}`)
			case n < 3:
				jsonReply(w, 200, `{"id":"ins-5","status":"running","busy":true}`)
			default:
				jsonReply(w, 200, `{"id":"ins-5","status":"running","busy":false,"operation":null}`)
			}
		case "POST /v1/cloud/instances/ins-6/stop":
			jsonReply(w, 202, `{"id":"ins-6","status":"running","busy":true}`)
		case "GET /v1/cloud/instances/ins-6":
			jsonReply(w, 200, `{"id":"ins-6","status":"running","busy":true}`)
		case "DELETE /v1/cloud/instances/ins-5":
			jsonReply(w, 202, `{"id":"ins-5","status":"deleting","busy":true}`)
		default:
			jsonReply(w, 404, `{"status":404,"code":"not_found","title":"Introuvable"}`)
		}
	})
	r := run(t, runOpts{env: f.env(t)}, "network", "private-networks", "create", "--project-id", "prj-1", "--name", "prod-net", "--wait", "-o", "id")
	if r.code != 0 || r.stdout != "pn-9\n" || polls["GET /v1/operations/op-1"] != 3 {
		t.Fatalf("opération : %d %q %q %v", r.code, r.stdout, r.stderr, polls)
	}
	r = run(t, runOpts{env: f.env(t)}, "vps", "reinstall", "vps-7c2e4a91", "--yes", "--wait")
	if r.code != exitError || !strings.Contains(r.stderr, "Opération op-2 en échec : vps_unreachable : Nœud injoignable.") {
		t.Fatalf("opération en échec : %d %s", r.code, r.stderr)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "create", "--project-id", "prj-1", "--name", "x", "--wait", "-o", "id")
	if r.code != 0 || r.stdout != "ins-5\n" || polls["GET /v1/cloud/instances/ins-5"] != 3 {
		t.Fatalf("ressource (busy suivi) : %d %q %v", r.code, r.stdout, polls)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "stop", "ins-6", "--wait", "--timeout", "20ms")
	if r.code != exitTimeout || !strings.Contains(r.stderr, "Toujours running après 20ms") {
		t.Fatalf("délai : %d %s", r.code, r.stderr)
	}
	r = run(t, runOpts{env: f.env(t)}, "cloud", "instances", "delete", "ins-5", "--yes", "--wait")
	if r.code != 0 || r.stdout != "Supprimé.\n" {
		t.Fatalf("suppression attendue : %d %q %s", r.code, r.stdout, r.stderr)
	}
	var del *recorded
	for _, q := range f.requests {
		if q.method == "DELETE" {
			del = q
		}
	}
	if del == nil || del.body != `{"confirm":true}` || polls["GET /v1/cloud/instances/ins-5"] != 5 {
		t.Fatalf("confirm de l’API, attente de la disparition : %v %v", del, polls)
	}
}

func TestConfirmation(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		w.WriteHeader(204)
	})
	r := run(t, runOpts{env: f.env(t)}, "cloud", "ssh-keys", "delete", "sshk-1")
	if r.code != exitUsage || !strings.Contains(r.stderr, "confirmation nécessaire. Ajoutez --yes") || len(f.requests) != 0 {
		t.Fatalf("sans terminal : %d %s", r.code, r.stderr)
	}
	r = run(t, runOpts{env: f.env(t), stdinTTY: true, stdin: "non\n"}, "cloud", "ssh-keys", "delete", "sshk-1")
	if r.code != exitError || !strings.Contains(r.stderr, "Retirer une clé SSH sshk-1 ? Tapez « oui » pour confirmer") || !strings.Contains(r.stderr, "Annulé") || len(f.requests) != 0 {
		t.Fatalf("refus : %d %s", r.code, r.stderr)
	}
	r = run(t, runOpts{env: f.env(t), stdinTTY: true, stdin: "oui\n"}, "cloud", "ssh-keys", "delete", "sshk-1")
	if r.code != 0 || len(f.requests) != 1 || f.requests[0].method != "DELETE" || r.stdout != "Fait.\n" {
		t.Fatalf("accord : %d %s %d", r.code, r.stderr, len(f.requests))
	}
	r = run(t, runOpts{env: f.env(t)}, "network", "private-networks", "delete", "pn-1", "--dry-run")
	if r.code != 0 || len(f.requests) != 2 || f.requests[1].query != "dry_run=true" {
		t.Fatalf("simulation sans question : %d %s", r.code, r.stderr)
	}
}

func TestCleEtConfiguration(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.URL.Path == "/v1/account/api-keys/current" {
			jsonReply(w, 200, `{"id":"key-5d0e1b","name":"Portable de Rose","prefix":"clk_test_9f2c","scopes":["cloud:read","cloud:write"],"cloud_project":"prj-4c1e9a20","expires_at":null}`)
			return
		}
		jsonReply(w, 200, `{"data":[]}`)
	})
	cfg := filepath.Join(t.TempDir(), "sous", "config.json")
	env := map[string]string{"CORCELINK_API_ENDPOINT": f.srv.URL + "/v1", "CORCELINK_CONFIG": cfg}
	var all strings.Builder
	keep := func(r result) result { all.WriteString(r.stdout + r.stderr); return r }
	r := keep(run(t, runOpts{env: env, stdinTTY: true, secret: testKey + "\n"}, "login", "--debug"))
	if r.code != 0 || !strings.Contains(r.stderr, "Clé d’API (elle ne s’affiche pas)") || !strings.Contains(r.stdout, "Portable de Rose (clk_test_9f2c…)") || !strings.Contains(r.stdout, "prj-4c1e9a20") {
		t.Fatalf("login : %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
	st, err := os.Stat(cfg)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("droits du fichier : %v %v", st, err)
	}
	if d, _ := os.Stat(filepath.Dir(cfg)); d.Mode().Perm() != 0o700 {
		t.Fatalf("droits du dossier : %v", d.Mode())
	}
	r = keep(run(t, runOpts{env: env}, "cloud", "projects", "list", "--debug"))
	if r.code != 0 || f.requests[len(f.requests)-1].header.Get("Authorization") != "Bearer "+testKey || !strings.Contains(r.stderr, "debug : GET ") {
		t.Fatalf("clé enregistrée non utilisée : %d %s", r.code, r.stderr)
	}
	r = keep(run(t, runOpts{env: env}, "config", "show"))
	if !strings.Contains(r.stdout, "Clé               enregistrée") || !strings.Contains(r.stdout, "Profil            default") {
		t.Fatalf("config show :\n%s", r.stdout)
	}
	keep(run(t, runOpts{env: env}, "config", "set", "lang", "en"))
	r = keep(run(t, runOpts{env: env}, "config", "show"))
	if !strings.Contains(r.stdout, "Language") {
		t.Fatalf("langue du profil :\n%s", r.stdout)
	}
	r = keep(run(t, runOpts{env: env, stdin: testKey + "\n"}, "login", "--profile", "ci"))
	if r.code != 0 {
		t.Fatalf("second profil : %s", r.stderr)
	}
	r = keep(run(t, runOpts{env: env}, "config", "use", "ci"))
	r = keep(run(t, runOpts{env: env}, "config", "show"))
	if !strings.Contains(r.stdout, "ci") || !strings.Contains(r.stdout, "default, ci") && !strings.Contains(r.stdout, "ci, default") {
		t.Fatalf("profils :\n%s", r.stdout)
	}
	r = keep(run(t, runOpts{env: env}, "logout", "--profile", "ci"))
	b, _ := os.ReadFile(cfg)
	if strings.Count(string(b), testKey) != 1 {
		t.Fatalf("logout : clé encore là\n%s", b)
	}
	// Clé refusée : rien d'enregistré
	cfg2 := filepath.Join(t.TempDir(), "c.json")
	r = keep(run(t, runOpts{env: map[string]string{"CORCELINK_API_ENDPOINT": f.srv.URL + "/v1", "CORCELINK_CONFIG": cfg2}, stdin: "clk_mauvaise\n"}, "login"))
	if _, err := os.Stat(cfg2); r.code != exitError || err == nil || !strings.Contains(r.stderr, "Clé refusée par l’API : rien n’est enregistré.") {
		t.Fatalf("clé refusée : %d %s", r.code, r.stderr)
	}
	if strings.Contains(all.String(), testKey) || strings.Contains(all.String(), "clk_mauvaise") {
		t.Fatalf("une clé a été affichée :\n%s", all.String())
	}
}

func TestDocumentBinaire(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		w.Header().Set("Content-Type", "application/pdf")
		fmt.Fprint(w, "%PDF-1.7 faux")
	})
	r := run(t, runOpts{env: f.env(t), stdoutTTY: true}, "billing", "invoices", "pdf", "inv-1")
	if r.code != exitUsage || !strings.Contains(r.stderr, "--file <fichier>") || len(f.requests) != 0 {
		t.Fatalf("PDF vers le terminal : %d %s", r.code, r.stderr)
	}
	out := filepath.Join(t.TempDir(), "facture.pdf")
	r = run(t, runOpts{env: f.env(t), stdoutTTY: true}, "billing", "invoices", "pdf", "inv-1", "--file", out)
	b, _ := os.ReadFile(out)
	if r.code != 0 || string(b) != "%PDF-1.7 faux" || !strings.Contains(r.stderr, "écrit (13 octets)") {
		t.Fatalf("PDF : %d %s %q", r.code, r.stderr, b)
	}
}

func TestApiEtCompletion(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		jsonReply(w, 200, `{"data":[{"id":"prj-1","name":"site"}]}`)
	})
	r := run(t, runOpts{env: f.env(t)}, "api", "GET", "/v1/cloud/projects?limit=5", "--query", "region=fr-lys-1")
	if r.code != 0 || !strings.Contains(r.stdout, "\"id\": \"prj-1\"") || f.requests[0].path != "/v1/cloud/projects" || f.requests[0].query != "limit=5&region=fr-lys-1" {
		t.Fatalf("api : %d %s %s", r.code, r.stdout, f.requests[0].query)
	}
	env := map[string]string{"CORCELINK_CONFIG": filepath.Join(t.TempDir(), "c.json")}
	r = run(t, runOpts{env: env}, "__complete", "cloud", "instances", "re")
	if r.stdout != "reboot\nreinstall\nrescue\nresize\n" {
		t.Fatalf("complétion : %q", r.stdout)
	}
	r = run(t, runOpts{env: env}, "__complete", "cloud", "instances", "list", "--status", "r")
	if r.stdout != "running\n" {
		t.Fatalf("valeurs : %q", r.stdout)
	}
	for _, sh := range []string{"bash", "zsh", "fish"} {
		r = run(t, runOpts{env: env}, "completion", sh)
		if r.code != 0 || !strings.Contains(r.stdout, "corcelink __complete") {
			t.Fatalf("script %s : %s", sh, r.stdout)
		}
	}
}
