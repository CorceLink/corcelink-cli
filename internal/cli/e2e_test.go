//go:build e2e

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBoutEnBout : la ligne de commande contre l'API servie par le banc (tests/terraform/serveur-api.php), avec la
// vraie attente (Poll de 500 ms). CORCELINK_API_ENDPOINT et CORCELINK_API_KEY viennent du test PHP ; la clé passe
// par « corcelink login » sur l'entrée standard, puis par le fichier de configuration, jamais par une option.
func TestBoutEnBout(t *testing.T) {
	endpoint, key := os.Getenv("CORCELINK_API_ENDPOINT"), os.Getenv("CORCELINK_API_KEY")
	if endpoint == "" || key == "" {
		t.Skip("CORCELINK_API_ENDPOINT et CORCELINK_API_KEY absents")
	}
	cfg := filepath.Join(t.TempDir(), "config.json")
	env := map[string]string{"CORCELINK_API_ENDPOINT": endpoint, "CORCELINK_CONFIG": cfg, "LANG": "fr_FR.UTF-8"}
	var seen strings.Builder
	cli := func(stdin string, args ...string) result {
		t.Helper()
		r := runReal(t, env, stdin, args...)
		seen.WriteString(r.stdout + r.stderr)
		t.Logf("$ corcelink %s → %d\n%s%s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
		return r
	}
	must := func(r result) string {
		t.Helper()
		if r.code != 0 {
			t.Fatalf("code %d : %s", r.code, r.stderr)
		}
		return strings.TrimSpace(r.stdout)
	}

	must(cli(key+"\n", "login"))
	prj := must(cli("", "cloud", "projects", "create", "--name", "site-formation", "--region", "fr-lys-1", "-o", "id"))
	ssh := must(cli("", "cloud", "ssh-keys", "create", "--name", "rose-portable", "--public-key", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcH rose@portable", "-o", "id"))
	net := must(cli("", "network", "private-networks", "create", "--project-id", prj, "--name", "prod-net", "--cidr", "10.30.0.0/24", "--wait", "-o", "id"))
	if !strings.HasPrefix(net, "pn-") {
		t.Fatalf("réseau : %q", net)
	}
	// Famille sur demande : 422 rendu avec l'option en cause
	r := cli("", "cloud", "instances", "create", "--project-id", prj, "--name", "x-1", "--type", "x1-32", "--image", "debian-13", "--ssh-key-ids", ssh)
	if r.code != exitError || !strings.Contains(r.stderr, "(--type)") {
		t.Fatalf("famille sur demande : %d %s", r.code, r.stderr)
	}
	ins := must(cli("", "cloud", "instances", "create", "--project-id", prj, "--name", "web-1", "--type", "e1-2", "--image", "debian-13", "--ssh-key-ids", ssh,
		"--private-network.id", net, "--private-network.ip", "10.30.0.11", "--tags", "env=prod", "--wait", "-o", "id"))
	list := must(cli("", "cloud", "instances", "list", "--tag", "env=prod"))
	if !strings.Contains(list, ins) || !strings.Contains(list, "running") {
		t.Fatalf("liste :\n%s", list)
	}
	get := must(cli("", "cloud", "instances", "get", ins, "-o", "json"))
	if !strings.Contains(get, `"address": "10.30.0.11"`) || !strings.Contains(get, `"busy": false`) {
		t.Fatalf("fiche :\n%s", get)
	}
	// Arrêt, démarrage, redémarrage enchaînés : chaque --wait attend que l'action soit finie (busy: false)
	if out := must(cli("", "cloud", "instances", "stop", ins, "--wait", "--fields", "status")); !strings.Contains(out, "stopped") {
		t.Fatalf("arrêt : %s", out)
	}
	if out := must(cli("", "cloud", "instances", "start", ins, "--wait")); !strings.Contains(out, "running") {
		t.Fatalf("démarrage : %s", out)
	}
	must(cli("", "cloud", "instances", "reboot", ins, "--wait"))
	must(cli("", "cloud", "instances", "resize", ins, "--type", "e1-4", "--wait"))
	if out := must(cli("", "cloud", "instances", "list", "--fields", "id,type,status")); !strings.Contains(out, "e1-4") {
		t.Fatalf("type changé : %s", out)
	}
	// Suppression : sans --yes hors d'un terminal, rien ; avec --yes, attendue jusqu'à sa disparition
	if r := cli("", "cloud", "instances", "delete", ins); r.code != exitUsage {
		t.Fatalf("suppression sans confirmation : %d", r.code)
	}
	if out := must(cli("", "cloud", "instances", "delete", ins, "--yes", "--wait")); out != "Supprimé." {
		t.Fatalf("suppression : %q", out)
	}
	must(cli("", "network", "private-networks", "delete", net, "--yes", "--wait"))
	must(cli("", "cloud", "ssh-keys", "delete", ssh, "--yes"))
	must(cli("", "cloud", "projects", "delete", prj, "--yes"))
	if out := must(cli("", "cloud", "instances", "list", "-o", "id")); out != "" {
		t.Fatalf("instances restantes : %q", out)
	}
	if strings.Contains(seen.String(), key) {
		t.Fatal("la clé a été affichée")
	}
	t.Log("tout est supprimé")
}

// TestVraiServeur (API 1.42.1) : la ligne de commande contre le vrai point d'entrée de l'API derrière un vrai serveur HTTP
// (php -S, puis nginx devant php-fpm), lancé par tests/api-http-3671.php avec une clé du mode test. La commande d'un VPS
// reçoit un 202 avec Location : une seule requête part (vue par --debug), aucune vers Location, l'opération est lue dans
// le corps. CORCELINK_E2E_HTTP=1 : jamais lancé par l'essai du cloud (tests/terraform/serveur-api.php).
func TestVraiServeur(t *testing.T) {
	endpoint, key := os.Getenv("CORCELINK_API_ENDPOINT"), os.Getenv("CORCELINK_API_KEY")
	if os.Getenv("CORCELINK_E2E_HTTP") != "1" || endpoint == "" || key == "" {
		t.Skip("CORCELINK_E2E_HTTP, CORCELINK_API_ENDPOINT et CORCELINK_API_KEY absents")
	}
	env := map[string]string{"CORCELINK_API_ENDPOINT": endpoint, "CORCELINK_CONFIG": filepath.Join(t.TempDir(), "config.json"), "LANG": "fr_FR.UTF-8"}
	if r := runReal(t, env, key+"\n", "login"); r.code != 0 {
		t.Fatalf("login : %d %s", r.code, r.stderr)
	}
	r := runReal(t, env, "", "vps", "order", "--product", "vps-start", "--billing-cycle", "monthly", "--image", "debian-13", "--hostname", "web-0311.rubinelle.example",
		"--reseller-ref", "cli-0311.web", "--waive-withdrawal", "--debug", "-o", "json")
	t.Logf("$ corcelink vps order … → %d\n%s%s", r.code, r.stdout, r.stderr)
	if r.code != 0 || !strings.Contains(r.stdout, `"id": "op-7E57`) || !strings.Contains(r.stdout, `"type": "vps.order"`) {
		t.Fatalf("commande : %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	var reqs []string
	for _, l := range strings.Split(r.stderr, "\n") {
		if strings.HasPrefix(l, "debug : ") && strings.Contains(l, " → ") {
			reqs = append(reqs, l)
		}
	}
	if len(reqs) != 1 || !strings.Contains(reqs[0], "POST "+endpoint+"/compute/vps → 202 ") {
		t.Fatalf("requêtes envoyées : %q (une seule, reçue en 202)", reqs)
	}
	if strings.Contains(r.stdout+r.stderr, key) {
		t.Fatal("la clé a été affichée")
	}
	t.Log("202 lu sans redirection : " + reqs[0])
}

func runReal(t *testing.T, env map[string]string, stdin string, args ...string) result {
	t.Helper()
	var out, errb strings.Builder
	code := Main(args, Options{
		Version: "e2e", Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errb,
		Env:  func(k string) string { return env[k] },
		Poll: 500 * time.Millisecond,
	})
	return result{code, out.String(), errb.String()}
}
