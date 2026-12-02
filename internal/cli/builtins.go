package cli

import (
	"bufio"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/corcelink/corcelink-cli/internal/api"
	"github.com/corcelink/corcelink-cli/internal/spec"
)

// options d'un outil : --nom valeur ou --nom=valeur, pour les noms permis.
func (a *app) toolFlags(toks []token, allowed ...string) (map[string][]string, []string, error) {
	flags := map[string][]string{}
	var words []string
	ok := map[string]bool{}
	for _, n := range allowed {
		ok[n] = true
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.flag == "" {
			words = append(words, t.word)
			continue
		}
		if !ok[t.flag] {
			return nil, nil, usageError{a.t("unknown_option", t.flag)}
		}
		val := t.value
		if !t.hasValue {
			if i+1 >= len(toks) {
				return nil, nil, usageError{a.t("missing_value", t.flag)}
			}
			i++
			val = toks[i].raw
		}
		flags[t.flag] = append(flags[t.flag], val)
	}
	return flags, words, nil
}

// login : la clé est lue sans écho (ou sur l'entrée standard dans un script), vérifiée auprès de l'API, puis
// enregistrée dans le profil. Elle n'est jamais affichée, ni passée en option (elle finirait dans l'historique).
func (a *app) login(toks []token) error {
	flags, words, err := a.toolFlags(toks, "endpoint")
	if err != nil {
		return err
	}
	if len(words) > 0 {
		return usageError{a.t("too_many_args", strings.Join(words, " "))}
	}
	if a.gHelp {
		fmt.Fprintln(a.Stdout, a.t("b_login"))
		fmt.Fprintln(a.Stdout, "\n  corcelink login [--profile <nom>] [--endpoint <adresse>]")
		fmt.Fprintln(a.Stdout, "  echo \"$CLE\" | corcelink login --profile ci")
		return nil
	}
	if v := flags["endpoint"]; len(v) > 0 {
		u, err := url.Parse(v[len(v)-1])
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return usageError{"--endpoint : https://…/v1"}
		}
		a.gEndpoint = strings.TrimRight(v[len(v)-1], "/")
	}
	var key string
	if a.StdinTTY && a.ReadSecret != nil {
		fmt.Fprint(a.Stderr, a.t("key_prompt"))
		key, err = a.ReadSecret()
		fmt.Fprintln(a.Stderr)
		if err != nil {
			return err
		}
	} else {
		line, _ := bufio.NewReader(a.Stdin).ReadString('\n')
		key = line
	}
	key = strings.TrimSpace(key)
	if key == "" {
		fmt.Fprintln(a.Stderr, a.t("key_empty"))
		return exitErr{exitUsage}
	}
	fmt.Fprintln(a.Stderr, a.t("key_checking"))
	cl := a.client(key)
	zero := 2
	res, err := cl.Do(a.ctx(), api.Request{Method: http.MethodGet, Path: "/account/api-keys/current", Retries: &zero})
	details := true
	if err != nil {
		e, _ := err.(*api.Error)
		switch {
		case e != nil && e.Status == http.StatusForbidden && e.Code == "missing_scope":
			// La clé est reconnue ; il lui manque account:read pour lire ses propres détails.
			details = false
		case e != nil && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden):
			fmt.Fprintln(a.Stderr, a.t("key_refused"))
			return a.apiError(nil, err)
		default:
			return a.apiError(nil, err)
		}
	}
	p := a.cfg.ensure(a.profile)
	p.APIKey = key
	if a.gEndpoint != "" && a.gEndpoint != api.DefaultEndpoint {
		p.Endpoint = a.gEndpoint
	}
	if a.cfg.Default == "" {
		a.cfg.Default = a.profile
	}
	if err := a.cfg.save(); err != nil {
		return err
	}
	fmt.Fprintln(a.Stderr, a.t("key_saved", a.profile, a.cfg.path))
	if !details {
		fmt.Fprintln(a.Stderr, a.t("key_no_details"))
	} else if v, err := parseJSON(res.Body); err == nil {
		o := unwrap(v)
		var rows [][]string
		name := o.str("name")
		if pre := o.str("prefix"); pre != "" {
			name = strings.TrimSpace(name + " (" + pre + "…)")
		}
		rows = append(rows, []string{a.t("key_name"), name})
		if s, ok := o.get("scopes"); ok {
			rows = append(rows, []string{a.t("key_scopes"), a.cell(s)})
		}
		if pr := o.str("cloud_project"); pr != "" {
			rows = append(rows, []string{a.t("key_project"), pr})
		}
		if ex := o.str("expires_at"); ex != "" {
			rows = append(rows, []string{a.t("key_expires"), ex})
		}
		writeRows(a.Stdout, rows)
	}
	if a.Env("CORCELINK_API_KEY") != "" {
		fmt.Fprintln(a.Stderr, a.t("key_env_note"))
	}
	return nil
}

func (a *app) logout(toks []token) error {
	if _, words, err := a.toolFlags(toks); err != nil {
		return err
	} else if len(words) > 0 {
		return usageError{a.t("too_many_args", strings.Join(words, " "))}
	}
	p, ok := a.cfg.Profiles[a.profile]
	if !ok || p == nil || p.APIKey == "" {
		fmt.Fprintln(a.Stderr, a.t("key_none", a.profile))
		return nil
	}
	p.APIKey = ""
	if err := a.cfg.save(); err != nil {
		return err
	}
	fmt.Fprintln(a.Stderr, a.t("key_removed", a.profile))
	return nil
}

func (a *app) configCmd(toks []token) error {
	_, words, err := a.toolFlags(toks)
	if err != nil {
		return err
	}
	if len(words) == 0 || a.gHelp {
		fmt.Fprintln(a.Stdout, a.t("b_config"))
		fmt.Fprintln(a.Stdout, "\n  "+a.t("cfg_usage"))
		return nil
	}
	switch words[0] {
	case "show":
		p := a.cfg.profile(a.profile)
		key := a.t("cfg_key_none")
		switch {
		case a.Env("CORCELINK_API_KEY") != "":
			key = a.t("cfg_key_env")
		case p.APIKey != "":
			key = a.t("cfg_key_saved")
		}
		lang := p.Lang
		if lang == "" {
			lang = a.lang
		}
		rows := [][]string{
			{a.t("cfg_file"), a.cfg.path},
			{a.t("cfg_profile"), a.profile},
			{a.t("cfg_endpoint"), a.endpoint()},
			{a.t("cfg_key"), key},
			{a.t("cfg_lang"), lang},
			{a.t("cfg_output"), a.output},
		}
		if names := a.cfg.names(); len(names) > 0 {
			rows = append(rows, []string{a.t("cfg_profiles"), strings.Join(names, ", ")})
		}
		writeRows(a.Stdout, rows)
		return nil
	case "set", "unset":
		if (words[0] == "set" && len(words) != 3) || (words[0] == "unset" && len(words) != 2) {
			return usageError{a.t("cfg_usage")}
		}
		p := a.cfg.ensure(a.profile)
		val := ""
		if words[0] == "set" {
			val = words[2]
		}
		switch words[1] {
		case "endpoint":
			if val != "" {
				if u, err := url.Parse(val); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
					return usageError{"endpoint : https://…/v1"}
				}
			}
			p.Endpoint = strings.TrimRight(val, "/")
		case "lang":
			if val != "" && val != "fr" && val != "en" {
				return usageError{a.t("bad_lang")}
			}
			p.Lang = val
		case "output":
			if val != "" && val != "table" && val != "json" && val != "id" {
				return usageError{a.t("bad_output")}
			}
			p.Output = val
		default:
			return usageError{a.t("cfg_bad_key", words[1])}
		}
		if err := a.cfg.save(); err != nil {
			return err
		}
		if words[0] == "set" {
			fmt.Fprintln(a.Stderr, a.t("cfg_set", words[1], a.profile))
		} else {
			fmt.Fprintln(a.Stderr, a.t("cfg_unset", words[1], a.profile))
		}
		return nil
	case "use":
		if len(words) != 2 {
			return usageError{a.t("cfg_usage")}
		}
		if _, ok := a.cfg.Profiles[words[1]]; !ok {
			return usageError{a.t("cfg_no_profile", words[1])}
		}
		a.cfg.Default = words[1]
		if err := a.cfg.save(); err != nil {
			return err
		}
		fmt.Fprintln(a.Stderr, a.t("cfg_use", words[1]))
		return nil
	}
	return usageError{a.t("cfg_usage")}
}

// apiCmd : corcelink api GET /cloud/instances --query region=fr-lys-1 ; sortie JSON par défaut.
func (a *app) apiCmd(toks []token) error {
	flags, words, err := a.toolFlags(toks, "query")
	if err != nil {
		return err
	}
	if len(words) != 2 || a.gHelp {
		if a.gHelp {
			fmt.Fprintln(a.Stdout, a.t("b_api"))
			fmt.Fprintln(a.Stdout, "\n  "+a.t("api_usage"))
			return nil
		}
		return usageError{a.t("api_usage")}
	}
	method := strings.ToUpper(words[0])
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return usageError{a.t("api_usage")}
	}
	path := words[1]
	if strings.HasPrefix(path, "/v1/") {
		path = path[3:]
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	q := url.Values{}
	if p, raw, ok := strings.Cut(path, "?"); ok {
		path = p
		if parsed, err := url.ParseQuery(raw); err == nil {
			q = parsed
		}
	}
	for _, kv := range flags["query"] {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return usageError{a.t("bad_map", "query", kv)}
		}
		q.Add(k, v)
	}
	var body []byte
	if a.gDataSet {
		if body, err = a.readData(a.gData); err != nil {
			return err
		}
		if _, err := parseJSON(body); err != nil {
			return usageError{a.t("bad_data", err.Error())}
		}
	}
	key, err := a.apiKey()
	if err != nil {
		return err
	}
	if a.gOutput == "" {
		a.output = "json"
	}
	res, err := a.client(key).Do(a.ctx(), api.Request{Method: method, Path: path, Query: q, Body: body})
	if err != nil {
		return a.apiError(nil, err)
	}
	if len(res.Body) == 0 {
		if a.output == "table" {
			fmt.Fprintln(a.Stdout, a.t("done"))
		}
		return nil
	}
	ct := res.Header.Get("Content-Type")
	if ct != "" && !strings.Contains(ct, "json") {
		return a.writeBinary(res.Body)
	}
	return a.print(nil, res.Body, true)
}

// ---- Complétion

const bashScript = `# corcelink : complétion pour bash. À charger : source <(corcelink completion bash)
_corcelink() {
  local cur="${COMP_WORDS[COMP_CWORD]}"
  local IFS=$'\n'
  COMPREPLY=( $(corcelink __complete "${COMP_WORDS[@]:1:COMP_CWORD-1}" "$cur" 2>/dev/null) )
}
complete -o default -F _corcelink corcelink
`

const zshScript = `#compdef corcelink
# corcelink : complétion pour zsh. À charger : source <(corcelink completion zsh)
_corcelink() {
  local -a cands
  cands=("${(@f)$(corcelink __complete "${(@)words[2,CURRENT-1]}" "${words[CURRENT]}" 2>/dev/null)}")
  compadd -a cands
}
compdef _corcelink corcelink
`

const fishScript = `# corcelink : complétion pour fish. À charger : corcelink completion fish | source
complete -c corcelink -f -a '(corcelink __complete (commandline -opc)[2..-1] (commandline -ct) 2>/dev/null)'
`

func (a *app) completion(toks []token) error {
	_, words, err := a.toolFlags(toks)
	if err != nil {
		return err
	}
	if len(words) != 1 {
		return usageError{a.t("compl_usage")}
	}
	switch words[0] {
	case "bash":
		fmt.Fprint(a.Stdout, bashScript)
	case "zsh":
		fmt.Fprint(a.Stdout, zshScript)
	case "fish":
		fmt.Fprint(a.Stdout, fishScript)
	default:
		return usageError{a.t("compl_usage")}
	}
	return nil
}

// complete : les mots possibles après ceux déjà tapés (le dernier est le mot en cours).
func (a *app) complete(args []string) error {
	typed := append([]string{}, args...)
	cur := ""
	if len(typed) > 0 {
		cur, typed = typed[len(typed)-1], typed[:len(typed)-1]
	}
	var out []string
	n := a.root
	var cmd *spec.Command
	var prevFlag string
	for _, w := range typed {
		if strings.HasPrefix(w, "-") {
			prevFlag = strings.TrimLeft(w, "-")
			if strings.Contains(prevFlag, "=") {
				prevFlag = ""
			}
			continue
		}
		prevFlag = ""
		if cmd != nil {
			continue
		}
		if c, ok := n.children[w]; ok {
			n = c
			cmd = n.cmd
		}
	}
	// Valeur d'une option à choix
	if prevFlag != "" && !strings.HasPrefix(cur, "-") {
		switch prevFlag {
		case "output", "o":
			out = []string{"table", "json", "id"}
		case "lang":
			out = []string{"fr", "en"}
		case "profile":
			out = a.cfg.names()
		}
		if cmd != nil {
			if d, ok := flagsOf(cmd)[prevFlag]; ok {
				if d.opt != nil {
					out = d.opt.Enum
				} else if d.field != nil {
					out = d.field.Enum
					if d.field.Type == "boolean" {
						out = []string{"true", "false"}
					}
				}
			}
		}
	} else if strings.HasPrefix(cur, "-") {
		for _, g := range globals {
			out = append(out, "--"+g.long)
		}
		if cmd != nil {
			for name := range flagsOf(cmd) {
				out = append(out, "--"+name)
			}
		}
	} else if cmd == nil {
		for name := range n.children {
			out = append(out, name)
		}
		if n == a.root {
			out = append(out, builtins...)
		}
	}
	sort.Strings(out)
	for _, o := range out {
		if strings.HasPrefix(o, cur) {
			fmt.Fprintln(a.Stdout, o)
		}
	}
	return nil
}
