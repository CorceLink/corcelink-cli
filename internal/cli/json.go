package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// object : un objet JSON qui garde l'ordre de ses clés (celui de l'API), pour les tableaux et les fiches.
type object struct {
	keys []string
	vals map[string]any
}

func (o *object) get(k string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.vals[k]
	return v, ok
}

func (o *object) str(k string) string {
	v, _ := o.get(k)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// MarshalJSON écrit l'objet dans l'ordre de ses clés.
func (o *object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(o.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// parseJSON lit une réponse : objets ordonnés (*object), listes ([]any), nombres exacts (json.Number).
func parseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("données après la fin du JSON")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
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
		o := &object{vals: map[string]any{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, _ := kt.(string)
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			if _, dup := o.vals[k]; !dup {
				o.keys = append(o.keys, k)
			}
			o.vals[k] = v
		}
		_, err := dec.Token()
		return o, err
	case '[':
		l := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			l = append(l, v)
		}
		_, err := dec.Token()
		return l, err
	}
	return nil, fmt.Errorf("JSON inattendu")
}

// compact : JSON sur une ligne (cellules des tableaux).
func compact(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// pretty : JSON indenté, en gardant l'ordre de l'API.
func pretty(data []byte) []byte {
	var b bytes.Buffer
	if err := json.Indent(&b, bytes.TrimSpace(data), "", "  "); err != nil {
		return data
	}
	b.WriteByte('\n')
	return b.Bytes()
}

func isScalar(v any) bool {
	switch v.(type) {
	case nil, string, bool, json.Number:
		return true
	}
	return false
}

// cell : une valeur lisible dans une cellule de tableau ou une ligne de fiche.
func (a *app) cell(v any) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		if x == "" {
			return "-"
		}
		return x
	case bool:
		if x {
			return a.t("yes")
		}
		return a.t("no")
	case json.Number:
		return x.String()
	case []any:
		if len(x) == 0 {
			return "-"
		}
		all := true
		parts := make([]string, 0, len(x))
		for _, e := range x {
			if !isScalar(e) {
				all = false
				break
			}
			parts = append(parts, a.cell(e))
		}
		if all {
			return strings.Join(parts, ", ")
		}
		// Liste d'objets : leurs adresses, sinon leurs identifiants (ipv4, ip_addresses…), sinon le JSON.
		for _, k := range []string{"address", "id"} {
			var vals []string
			for _, e := range x {
				o, ok := e.(*object)
				if !ok || o.str(k) == "" {
					vals = nil
					break
				}
				vals = append(vals, o.str(k))
			}
			if len(vals) > 0 {
				return strings.Join(vals, ", ")
			}
		}
		return compact(x)
	case *object:
		if len(x.keys) == 0 {
			return "-"
		}
		return compact(x)
	}
	return fmt.Sprint(v)
}
