// Command gen écrit le modèle des commandes de la ligne de commande (internal/spec/commandes.json) depuis la
// spécification OpenAPI de l'API CorceLink v1 (openapi/corcelink-api-v1.json). Lancé par go generate ./... .
//
// Une opération de l'API devient une commande dont les mots suivent son chemin : groupe (cloud, vps, network…),
// ressources, puis le verbe de son operationId (list, get, create, start…). Les paramètres du chemin sont des
// arguments, ceux de la requête et les champs du corps des options. Le générateur refuse deux commandes de même nom,
// une commande qui serait aussi un groupe, et une option qui en cache une autre.
package main

import (
	"encoding/json"

	"fmt"
	"github.com/corcelink/corcelink-cli/internal/spec"
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type (
	Model    = spec.Model
	Group    = spec.Group
	Command  = spec.Command
	Arg      = spec.Arg
	Option   = spec.Option
	Body     = spec.Body
	Field    = spec.Field
	Response = spec.Response
	Wait     = spec.Wait
)

// Globales de la ligne de commande : aucune option générée ne peut prendre ces noms.
var reserved = map[string]bool{"output": true, "profile": true, "lang": true, "wait": true, "timeout": true, "all": true, "yes": true,
	"data": true, "fields": true, "help": true, "debug": true, "file": true}

var groupNames = map[string][2]string{
	"account":    {"Votre compte, ses services et la clé d’API utilisée", "Your account, its services and the API key in use"},
	"affiliate":  {"Affiliation", "Affiliate programme"},
	"billing":    {"Factures et devis", "Invoices and quotes"},
	"catalog":    {"Régions, offres et images", "Regions, offers and images"},
	"cloud":      {"Cloud public", "Public cloud"},
	"dns":        {"Zones DNS publiques de vos domaines", "Public DNS zones of your domains"},
	"network":    {"Réseaux privés, passerelles NAT, interconnexions, VPN site à site, DHCP et DNS", "Private networks, NAT gateways, peerings, site-to-site VPN, DHCP and DNS"},
	"operations": {"Opérations longues", "Long-running operations"},
	"reseller":   {"Revente (comptes revendeurs)", "Reseller program (reseller accounts)"},
	"search":     {"Rechercher dans le compte", "Search the account"},
	"services":   {"Services du compte", "Account services"},
	"support":    {"Support", "Support"},
	"vps":        {"VPS", "VPS"},
	"webhooks":   {"Webhooks du compte", "Account webhooks"},
}

// Noms choisis à la main, quand la règle donnerait un nom bancal.
var overrides = map[string][]string{
	"search":           {"search"},
	"getCurrentApiKey": {"account", "api-keys", "current"},
	"replyTicket":      {"support", "tickets", "reply"},
	"getInvoicePdf":    {"billing", "invoices", "pdf"},
	"getQuotePdf":      {"billing", "quotes", "pdf"},
	"exportDnsZone":    {"network", "dns-zones", "export"},
	// 1.44.0 : zones DNS publiques et applications en un clic
	"exportPublicDnsZone":         {"dns", "zones", "export"},
	"importPublicDnsZone":         {"dns", "zones", "import"},
	"verifyPublicDnsZone":         {"dns", "zones", "verify"},
	"getPublicDnsPropagation":     {"dns", "zones", "propagation"},
	"listPublicDnsChanges":        {"dns", "zones", "changes"},
	"undoPublicDnsChange":         {"dns", "zones", "undo"},
	"getPublicDnsDnssec":          {"dns", "zones", "dnssec"},
	"setPublicDnsDnssec":          {"dns", "zones", "set-dnssec"},
	"updatePublicDnsRecords":      {"dns", "zones", "records", "batch"},
	"listApplications":            {"catalog", "applications", "list"},
	"getCloudBalance":             {"cloud", "balance"},
	"getCloudUsage":               {"cloud", "usage"},
	"getAccount":                  {"account", "get"},
	"listCloudAlerts":             {"cloud", "alerts", "list"},
	"getVpsMetrics":               {"vps", "metrics"},
	"getCloudInstanceMetrics":     {"cloud", "instances", "metrics"},
	"getCloudLoadBalancerMetrics": {"cloud", "load-balancers", "metrics"},
	// 1.39.0 : commandes d'un revendeur
	"orderVps":                {"vps", "order"},
	"changeVpsPlan":           {"vps", "change-plan"},
	"cancelVps":               {"vps", "cancel"},
	"withdrawVpsCancellation": {"vps", "withdraw-cancellation"},
	// 1.40.0 : signalements d'abus d'un revendeur
	"listAbuseReports":   {"reseller", "abuse", "list"},
	"getAbuseReport":     {"reseller", "abuse", "get"},
	"respondAbuseReport": {"reseller", "abuse", "respond"},
	// 1.41.0 : blocs d'adresses du revendeur
	"listExternalPrefixes":     {"reseller", "prefixes", "list"},
	"getExternalPrefix":        {"reseller", "prefixes", "get"},
	"reserveExternalAddresses": {"reseller", "prefixes", "reserve"},
	"unreserveExternalAddress": {"reseller", "prefixes", "unreserve"},
	// 1.42.0 : mode test, remise à zéro des données de test (clé clk_test_…)
	"resetTestData": {"reseller", "test-data", "reset"},
}

type specFile struct {
	Version    string
	Paths      map[string]any
	Schemas    map[string]any
	Parameters map[string]any
}

type operation struct {
	OperationID string
	Summary     string
	Description string
	Parameters  []map[string]any
	RequestBody map[string]any
	Responses   map[string]any
	Scopes      []string
	Status      string
}

// decode lit le JSON en gardant l'ordre des clés de chaque objet (clé « __keys ») : les options et les colonnes
// suivent l'ordre des champs de la spécification.
func decode(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := t.(json.Delim)
	if !ok {
		return t, nil
	}
	switch d {
	case '{':
		m := map[string]any{}
		var keys []string
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k := kt.(string)
			v, err := decode(dec)
			if err != nil {
				return nil, err
			}
			m[k] = v
			keys = append(keys, k)
		}
		_, err := dec.Token()
		m["__keys"] = keys
		return m, err
	default:
		var l []any
		for dec.More() {
			v, err := decode(dec)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		_, err := dec.Token()
		return l, err
	}
}

// keys : les clés d'un objet décodé, dans l'ordre du fichier.
func keys(m map[string]any) []string {
	k, _ := m["__keys"].([]string)
	return k
}

var s specFile

func main() {
	in, out := "openapi/corcelink-api-v1.json", "internal/spec/commandes.json"
	if len(os.Args) == 3 {
		in, out = os.Args[1], os.Args[2]
	}
	b, m, err := generate(in)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%d commandes (API %s) → %s\n", len(m.Commands), m.APIVersion, out)
}

// generate lit la spécification et rend le modèle en JSON.
func generate(in string) ([]byte, *Model, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, nil, err
	}
	tree, err := decode(json.NewDecoder(f))
	f.Close()
	if err != nil {
		return nil, nil, err
	}
	root := asMap(tree)
	comp := asMap(root["components"])
	s = specFile{Version: str(asMap(root["info"])["version"]), Paths: asMap(root["paths"]), Schemas: asMap(comp["schemas"]), Parameters: asMap(comp["parameters"])}
	m, err := build()
	if err != nil {
		return nil, nil, err
	}
	b, err := json.MarshalIndent(m, "", " ")
	return append(b, '\n'), m, err
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen :", err)
	os.Exit(1)
}

type rawOp struct {
	method, path string
	op           operation
}

func build() (*Model, error) {
	var ops []rawOp
	paths := keys(s.Paths)
	sort.Strings(paths)
	for _, p := range paths {
		item := asMap(s.Paths[p])
		for _, m := range []string{"get", "post", "put", "patch", "delete"} {
			raw, ok := item[m].(map[string]any)
			if !ok {
				continue
			}
			o := operation{OperationID: str(raw["operationId"]), Summary: str(raw["summary"]), Description: str(raw["description"]), RequestBody: asMap(raw["requestBody"]),
				Responses: orEmpty(asMap(raw["responses"])), Scopes: asList(raw["x-required-scopes"]), Status: str(raw["x-status"])}
			if l, ok := raw["parameters"].([]any); ok {
				for _, prm := range l {
					o.Parameters = append(o.Parameters, asMap(prm))
				}
			}
			if o.Status != "" && o.Status != "available" {
				continue // annoncée, pas encore servie
			}
			ops = append(ops, rawOp{strings.ToUpper(m), p, o})
		}
	}
	m := &Model{APIVersion: s.Version}
	seen := map[string]string{}
	for _, r := range ops {
		c, err := command(r, ops)
		if err != nil {
			return nil, fmt.Errorf("%s (%s %s) : %w", r.op.OperationID, r.method, r.path, err)
		}
		key := strings.Join(c.Words, " ")
		if prev, dup := seen[key]; dup {
			return nil, fmt.Errorf("« %s » serait à la fois %s et %s", key, prev, c.OperationID)
		}
		seen[key] = c.OperationID
		m.Commands = append(m.Commands, c)
	}
	// Une commande ne peut pas être aussi un groupe (corcelink cloud instances get <id> et … get autre).
	groups := map[string]bool{}
	for _, c := range m.Commands {
		for i := 1; i < len(c.Words); i++ {
			groups[strings.Join(c.Words[:i], " ")] = true
		}
	}
	for _, c := range m.Commands {
		if k := strings.Join(c.Words, " "); groups[k] {
			return nil, fmt.Errorf("« %s » est à la fois une commande et un groupe", k)
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		w := strings.Fields(k)
		g := Group{Words: w}
		if n, ok := groupNames[k]; ok {
			g.FR, g.EN = n[0], n[1]
		}
		m.Groups = append(m.Groups, g)
	}
	sort.Slice(m.Commands, func(i, j int) bool {
		return strings.Join(m.Commands[i].Words, " ") < strings.Join(m.Commands[j].Words, " ")
	})
	return m, nil
}

var reParam = regexp.MustCompile(`^\{.+\}$`)

func words(r rawOp) ([]string, error) {
	if w, ok := overrides[r.op.OperationID]; ok {
		return w, nil
	}
	var segs []string
	for _, p := range strings.Split(strings.Trim(r.path, "/"), "/") {
		if !reParam.MatchString(p) {
			segs = append(segs, p)
		}
	}
	if len(segs) == 0 {
		return nil, fmt.Errorf("chemin sans segment")
	}
	var group string
	switch {
	case segs[0] == "compute" && len(segs) > 1 && segs[1] == "vps":
		group, segs = "vps", segs[2:]
	case groupNames[segs[0]] != [2]string{}:
		group, segs = segs[0], segs[1:]
	default:
		return nil, fmt.Errorf("groupe inconnu « %s »", segs[0])
	}
	verb := leadingVerb(r.op.OperationID)
	if verb == "" {
		return nil, fmt.Errorf("verbe introuvable")
	}
	if n := len(segs); n > 0 {
		last := segs[n-1]
		switch {
		case last == verb:
			segs = segs[:n-1]
		case strings.HasPrefix(last, verb+"-") || strings.HasSuffix(last, "-"+verb):
			verb, segs = last, segs[:n-1]
		}
	}
	return append(append([]string{group}, segs...), verb), nil
}

func leadingVerb(id string) string {
	for i, r := range id {
		if unicode.IsUpper(r) {
			return id[:i]
		}
	}
	return id
}

// Résumé anglais tiré de l'operationId : createCloudInstance → Create cloud instance.
func english(id string) string {
	var b strings.Builder
	for i, r := range id {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte(' ')
		}
		if i == 0 {
			r = unicode.ToUpper(r)
		} else {
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	out := b.String()
	for _, f := range [][2]string{{" vps", " VPS"}, {" ip ", " IP "}, {" ips", " IPs"}, {" ip", " IP"}, {" dns", " DNS"}, {" dhcp", " DHCP"}, {" ssh", " SSH"},
		{" api ", " API "}, {" nat ", " NAT "}, {" iso", " ISO"}, {" pdf", " PDF"}} {
		out = strings.ReplaceAll(out, f[0], f[1])
	}
	return out
}

func kebab(name string) string {
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

func resolve(x map[string]any) (map[string]any, string) {
	name := ""
	for i := 0; i < 10; i++ {
		ref, ok := x["$ref"].(string)
		if !ok {
			break
		}
		parts := strings.Split(ref, "/")
		name = parts[len(parts)-1]
		switch parts[len(parts)-2] {
		case "schemas":
			x = asMap(s.Schemas[name])
		case "parameters":
			x = asMap(s.Parameters[name])
		default:
			return x, name
		}
	}
	return x, name
}

func str(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprintf("%d", int64(v))
		}
		return fmt.Sprintf("%g", v)
	case bool:
		return fmt.Sprintf("%t", v)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(strip(v))
		return string(b)
	}
}

// strip retire les clés d'ordre (« __keys ») avant d'écrire une valeur en JSON.
func strip(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if k != "__keys" {
				out[k] = strip(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = strip(e)
		}
		return out
	}
	return v
}

func enumOf(x map[string]any) []string {
	var out []string
	if e, ok := x["enum"].([]any); ok {
		for _, v := range e {
			out = append(out, str(v))
		}
	}
	return out
}

// Texte d'aide : sans markdown ni ligne « Permission requise » (montrée à part).
func plain(t string) string {
	t = strings.ReplaceAll(t, "**", "")
	t = strings.ReplaceAll(t, "`", "")
	var keep []string
	for _, l := range strings.Split(t, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Permission requise") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}

func command(r rawOp, all []rawOp) (Command, error) {
	w, err := words(r)
	if err != nil {
		return Command{}, err
	}
	c := Command{Words: w, OperationID: r.op.OperationID, Method: r.method, Path: r.path, SummaryFR: r.op.Summary, SummaryEN: english(r.op.OperationID),
		Description: plain(r.op.Description), Scopes: r.op.Scopes}
	// Confirmation demandée : suppressions, réinstallations (disque effacé), restaurations (disque remplacé).
	switch verb := w[len(w)-1]; {
	case r.method == "DELETE" && verb != "exit":
		c.Destructive = true
	case verb == "reinstall" || verb == "restore":
		c.Destructive = true
	}
	flags := map[string]string{}
	use := func(flag, what string) error {
		if reserved[flag] {
			return fmt.Errorf("l’option --%s (%s) prendrait le nom d’une option générale", flag, what)
		}
		if prev, ok := flags[flag]; ok {
			return fmt.Errorf("--%s serait à la fois %s et %s", flag, prev, what)
		}
		flags[flag] = what
		return nil
	}
	for _, p := range r.op.Parameters {
		p, _ := resolve(p)
		name, in := str(p["name"]), str(p["in"])
		sch, _ := p["schema"].(map[string]any)
		sch, _ = resolve(orEmpty(sch))
		switch in {
		case "path":
			c.Args = append(c.Args, Arg{Name: name, Example: str(sch["example"]), Pattern: str(sch["pattern"]), Desc: plain(str(p["description"]))})
		case "query", "header":
			if name == "Accept-Language" {
				continue // --lang
			}
			o := Option{Flag: kebab(name), Name: name, In: in, Type: scalarType(sch), Enum: enumOf(sch), Default: str(sch["default"]), Desc: plain(str(p["description"]))}
			if o.Desc == "" {
				o.Desc = plain(str(sch["description"]))
			}
			if err := use(o.Flag, "paramètre "+name); err != nil {
				return c, err
			}
			c.Options = append(c.Options, o)
		}
	}
	// Ordre des arguments : celui du chemin.
	order := map[string]int{}
	for i, seg := range strings.Split(r.path, "/") {
		order[strings.Trim(seg, "{}")] = i
	}
	sort.SliceStable(c.Args, func(i, j int) bool { return order[c.Args[i].Name] < order[c.Args[j].Name] })
	if rb := r.op.RequestBody; rb != nil {
		content, _ := rb["content"].(map[string]any)
		js, _ := content["application/json"].(map[string]any)
		sch, _ := js["schema"].(map[string]any)
		sch, _ = resolve(orEmpty(sch))
		b := &Body{Required: rb["required"] == true}
		req := map[string]bool{}
		for _, n := range asList(sch["required"]) {
			req[n] = true
		}
		props, _ := sch["properties"].(map[string]any)
		for _, name := range propOrder(sch) {
			pr, _ := props[name].(map[string]any)
			f := field(name, orEmpty(pr), req[name])
			if err := use(f.Flag, "champ "+name); err != nil {
				return c, err
			}
			for _, sub := range f.Sub {
				if err := use(sub.Flag, "champ "+name+"."+sub.Name); err != nil {
					return c, err
				}
			}
			b.Fields = append(b.Fields, f)
		}
		c.Body = b
	}
	c.Response = response(r)
	if c.Response.Paged {
		// Des pages seulement si la route lit le curseur (sinon --all n'aurait rien à suivre).
		c.Response.Paged = false
		for _, o := range c.Options {
			if o.Name == "cursor" {
				c.Response.Paged = true
			}
		}
	}
	c.Wait = wait(r, c, all)
	return c, nil
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func asList(x any) []string {
	var out []string
	if l, ok := x.([]any); ok {
		for _, v := range l {
			out = append(out, str(v))
		}
	}
	return out
}

// Les propriétés d'un schéma, dans l'ordre du fichier.
func propOrder(sch map[string]any) []string {
	return keys(asMap(sch["properties"]))
}

func scalarType(sch map[string]any) string {
	t := str(sch["type"])
	if t == "" {
		if one, ok := sch["oneOf"].([]any); ok {
			for _, v := range one {
				vs, _ := resolve(orEmpty(asMap(v)))
				if tt := str(vs["type"]); tt != "" && tt != "null" {
					return tt
				}
			}
		}
		return "string"
	}
	return t
}

func asMap(x any) map[string]any {
	m, _ := x.(map[string]any)
	return m
}

func field(name string, pr map[string]any, required bool) Field {
	pr, _ = resolve(pr)
	f := Field{Flag: kebab(name), Name: name, Required: required, Desc: plain(str(pr["description"])), Example: str(pr["example"])}
	if one, ok := pr["oneOf"].([]any); ok {
		var types []string
		var main map[string]any
		for _, v := range one {
			vs, _ := resolve(orEmpty(asMap(v)))
			t := str(vs["type"])
			if t == "null" {
				f.Nullable = true
				continue
			}
			types = append(types, t)
			if main == nil {
				main = vs
			}
		}
		if len(types) == 2 && ((types[0] == "string" && types[1] == "array") || (types[0] == "array" && types[1] == "string")) {
			f.Type = "string-or-strings"
			return f
		}
		if main != nil {
			if f.Desc == "" {
				f.Desc = plain(str(main["description"]))
			}
			if f.Example == "" {
				f.Example = str(main["example"])
			}
			pr = main
		}
	}
	f.Enum = enumOf(pr)
	switch t := str(pr["type"]); t {
	case "string", "integer", "number", "boolean":
		f.Type = t
	case "array":
		items, _ := resolve(orEmpty(asMap(pr["items"])))
		switch str(items["type"]) {
		case "string", "integer", "number":
			f.Type = "strings"
			if f.Example == "" {
				f.Example = str(items["example"])
			}
			if len(f.Enum) == 0 {
				f.Enum = enumOf(items)
			}
		default:
			f.Type = "json"
		}
	case "object":
		if _, ok := pr["additionalProperties"]; ok && pr["properties"] == nil {
			f.Type = "map"
			if ex, ok := pr["example"].(map[string]any); ok {
				var pairs []string
				for _, k := range keys(ex) {
					pairs = append(pairs, k+"="+str(ex[k]))
				}
				f.Example = strings.Join(pairs, ",")
			}
			break
		}
		f.Type = "json"
		props, _ := pr["properties"].(map[string]any)
		req := map[string]bool{}
		for _, n := range asList(pr["required"]) {
			req[n] = true
		}
		for _, sub := range propOrder(pr) {
			sp, _ := resolve(orEmpty(asMap(props[sub])))
			st := str(sp["type"])
			if st != "string" && st != "integer" && st != "number" && st != "boolean" {
				continue
			}
			sf := Field{Flag: f.Flag + "." + kebab(sub), Name: sub, Type: st, Required: req[sub], Enum: enumOf(sp), Example: str(sp["example"]), Desc: plain(str(sp["description"]))}
			f.Sub = append(f.Sub, sf)
		}
	default:
		f.Type = "json"
	}
	return f
}

func response(r rawOp) Response {
	codes := make([]string, 0)
	for _, code := range keys(r.op.Responses) {
		if strings.HasPrefix(code, "2") {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	if len(codes) == 0 {
		return Response{Kind: "empty"}
	}
	// La réponse d'une simulation (200, DryRunResult) n'est pas celle de l'opération (201, 202) : on prend l'autre.
	pick := codes[0]
	for _, code := range codes {
		if !isDryRun(r.op.Responses[code]) {
			pick = code
			break
		}
	}
	resp, _ := resolve(orEmpty(asMap(r.op.Responses[pick])))
	content, _ := resp["content"].(map[string]any)
	if len(keys(content)) == 0 {
		return Response{Kind: "empty"}
	}
	js, ok := content["application/json"].(map[string]any)
	if !ok {
		return Response{Kind: "binary", Media: keys(content)[0]}
	}
	sch, name := resolve(orEmpty(asMap(js["schema"])))
	props, _ := sch["properties"].(map[string]any)
	if data, ok := props["data"].(map[string]any); ok {
		ds, dname := resolve(data)
		if str(ds["type"]) == "array" {
			items, iname := resolve(orEmpty(asMap(ds["items"])))
			_, paged := props["next_cursor"]
			return Response{Kind: "list", Wrapped: true, Paged: paged, Columns: columns(items, iname), Schema: iname}
		}
		return Response{Kind: "object", Wrapped: true, Schema: dname}
	}
	if str(sch["type"]) == "array" {
		items, iname := resolve(orEmpty(asMap(sch["items"])))
		return Response{Kind: "list", Columns: columns(items, iname), Schema: iname}
	}
	return Response{Kind: "object", Schema: name}
}

func isDryRun(resp any) bool {
	r, _ := resolve(orEmpty(asMap(resp)))
	js := asMap(asMap(r["content"])["application/json"])
	_, name := resolve(orEmpty(asMap(js["schema"])))
	return name == "DryRunResult"
}

// Colonnes choisies pour les ressources les plus courantes (un champ pointé lit dans un objet).
var curated = map[string][]string{
	"CloudInstance":     {"id", "name", "status", "type", "zone", "ipv4", "created_at"},
	"CloudInstanceType": {"code", "family", "vcpu", "memory_gb", "disk_gb", "price.hourly", "availability"},
	"PrivateNetwork":    {"id", "name", "cidr", "status", "region", "members_count"},
	"Vps":               {"id", "hostname", "status", "plan.name", "region", "ip_addresses"},
	"Invoice":           {"id", "number", "status", "issued_at", "due_at", "paid_at"},
	"CloudVolume":       {"id", "name", "size_gb", "status", "instance_id", "zone"},
	"CloudIp":           {"id", "address", "status", "instance_id", "zone", "reverse_dns"},
	"Operation":         {"id", "type", "status", "resource.id", "created_at", "completed_at"},
	"Ticket":            {"id", "subject", "status", "priority", "updated_at"},
	"CloudSshKey":       {"id", "name", "type", "fingerprint", "created_at"},
	"CloudSnapshot":     {"id", "name", "status", "stored_gb", "origin", "created_at"},
}

// Colonnes d'un tableau : les champs les plus parlants d'abord, puis les autres valeurs simples, 6 au plus.
func columns(item map[string]any, name string) []string {
	if c, ok := curated[name]; ok {
		return c
	}
	props, _ := item["properties"].(map[string]any)
	scalar := func(n string) bool {
		p, _ := resolve(orEmpty(asMap(props[n])))
		t := scalarType(p)
		return t == "string" || t == "integer" || t == "number" || t == "boolean"
	}
	var cols []string
	has := map[string]bool{}
	for _, n := range []string{"id", "name", "address", "number", "subject", "type", "size", "status", "state", "region", "zone", "project_id", "amount", "total", "created_at", "date"} {
		if _, ok := props[n]; ok && scalar(n) && len(cols) < 6 {
			cols = append(cols, n)
			has[n] = true
		}
	}
	if len(cols) < 4 {
		for _, n := range propOrder(item) {
			if !has[n] && scalar(n) && len(cols) < 6 {
				cols = append(cols, n)
			}
		}
	}
	return cols
}

func transitional(enum []string) bool {
	for _, v := range enum {
		if v != "running" && (strings.HasSuffix(v, "ing") || v == "pending") {
			return true
		}
	}
	return false
}

func statusEnum(schemaName string) []string {
	sch := asMap(s.Schemas[schemaName])
	props, _ := sch["properties"].(map[string]any)
	st, _ := resolve(orEmpty(asMap(props["status"])))
	return enumOf(st)
}

func wait(r rawOp, c Command, all []rawOp) *Wait {
	if r.method == "GET" {
		return nil
	}
	if c.Response.Schema == "Operation" {
		return &Wait{Kind: "operation"}
	}
	if c.Response.Kind != "object" || c.Response.Schema == "" || !transitional(statusEnum(c.Response.Schema)) {
		return nil
	}
	getOf := func(path string) bool {
		for _, o := range all {
			if o.method == "GET" && o.path == path && response(o).Kind == "object" && response(o).Schema == c.Response.Schema {
				return true
			}
		}
		return false
	}
	w := &Wait{Kind: "resource"}
	switch verb := c.Words[len(c.Words)-1]; verb {
	case "start":
		w.Target = []string{"running", "active"}
	case "stop":
		w.Target = []string{"stopped"}
	}
	switch {
	case getOf(r.path):
		w.Get = r.path
	case strings.HasSuffix(trimStatic(r.path), "}") && getOf(trimStatic(r.path)):
		w.Get = trimStatic(r.path)
	default:
		for _, o := range all {
			if o.method == "GET" && strings.HasPrefix(o.path, r.path+"/{") && strings.Count(o.path[len(r.path)+1:], "/") == 0 && response(o).Kind == "object" && response(o).Schema == c.Response.Schema {
				w.Get, w.FromID = o.path, "id"
			}
		}
	}
	if w.Get == "" {
		return nil
	}
	if r.method == "DELETE" && w.Get == r.path {
		w.Kind = "gone" // la ressource elle-même est supprimée : on attend qu'elle disparaisse
	}
	return w
}

// trimStatic retire les segments fixes de la fin : /cloud/instances/{id}/start → /cloud/instances/{id}.
func trimStatic(p string) string {
	segs := strings.Split(p, "/")
	for len(segs) > 0 && !reParam.MatchString(segs[len(segs)-1]) {
		segs = segs[:len(segs)-1]
	}
	return strings.Join(segs, "/")
}
