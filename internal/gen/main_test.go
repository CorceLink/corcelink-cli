package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// Le modèle embarqué doit être celui de la spécification livrée avec la ligne de commande (go generate ./...).
func TestModeleAJour(t *testing.T) {
	b, m, err := generate("../../openapi/corcelink-api-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	cur, err := os.ReadFile("../spec/commandes.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, cur) {
		t.Fatal("internal/spec/commandes.json n’est plus à jour : lancez go generate ./...")
	}
	if len(m.Commands) < 200 {
		t.Fatalf("%d commandes seulement", len(m.Commands))
	}
}

func TestNoms(t *testing.T) {
	_, m, err := generate("../../openapi/corcelink-api-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range m.Commands {
		got[c.OperationID] = strings.Join(c.Words, " ")
	}
	for id, want := range map[string]string{
		"listCloudInstances":            "cloud instances list",
		"createCloudInstance":           "cloud instances create",
		"startCloudInstance":            "cloud instances start",
		"resizeCloudInstanceDisk":       "cloud instances disk resize",
		"enterCloudInstanceRescue":      "cloud instances rescue enter",
		"resetVpsRootPassword":          "vps reset-root-password",
		"rotateCloudWebhookSecret":      "cloud webhooks rotate-secret",
		"checkCloudAccess":              "cloud projects access-check",
		"bootVpsIso":                    "vps iso boot",
		"createPrivateNetwork":          "network private-networks create",
		"renewMemberLease":              "network private-networks members renew",
		"replyTicket":                   "support tickets reply",
		"getInvoicePdf":                 "billing invoices pdf",
		"search":                        "search",
		"setCloudProjectBudget":         "cloud projects budget set",
		"deleteResolverRuleAssociation": "network resolver-rule-associations delete",
	} {
		if got[id] != want {
			t.Errorf("%s : « %s », attendu « %s »", id, got[id], want)
		}
	}
}
