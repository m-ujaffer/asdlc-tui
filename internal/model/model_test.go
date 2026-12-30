package model

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/m-ujaffer/asdlc-tui/internal/spec"
)

const example = "../../examples/models/payments-system.yaml"

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, name, content string) (*Imported, error) {
	t.Helper()
	return Load(t.Context(), write(t, t.TempDir(), name, content), Builtin())
}

func TestExampleModel(t *testing.T) {
	m, err := Load(t.Context(), example, Builtin())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Bind(m.Model, m.Format, m.Raw, "FraudAgent")
	if err != nil {
		t.Fatal(err)
	}
	want := spec.Locks{
		"repo.name": "fraud-agent", "repo.description": "Scores card payments and explains why a payment was held.",
		"repo.domain": "risk", "repo.owner_squad": "payments", "repo.architect": "@acme-architect", "component": "agent-service",
	}
	if got := b.Locks(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	s := spec.Default()
	b.Locks().Apply(&s)
	slice := NewSlice(s, b)
	if slice.Source.ModelID != "payments-platform" || len(slice.Source.SHA256) != 64 || len(slice.Requirements) != 3 {
		t.Errorf("unexpected slice: %+v", slice)
	}
	if want := []string{"FraudAgent", "IF-Scoring", "IF-Ledger", "NFR-1", "NFR-2"}; !reflect.DeepEqual(slice.ElementIDs, want) {
		t.Errorf("elements are %v", slice.ElementIDs)
	}
	contracts := b.Contracts()
	if len(contracts) != 2 || contracts[0].File != "payment-scoring.openapi.yaml" ||
		!strings.Contains(contracts[0].Content, "name: paymentId") || !strings.Contains(contracts[1].Content, "asyncapi: 3.0.0") {
		t.Errorf("unexpected contracts: %+v", contracts)
	}
	if _, err := Bind(m.Model, m.Format, m.Raw, "Nobody"); err == nil || !strings.Contains(err.Error(), "FraudAgent, AnalystConsole") {
		t.Errorf("got %v", err)
	}
}

func TestLocalSlice(t *testing.T) {
	s := spec.Default()
	s.Repo.Name = "demo"
	var none *Binding
	if slice := NewSlice(s, none); slice.Source.Format != "local" || slice.Component.ID != "demo" {
		t.Errorf("got %+v", slice)
	}
	if none.Contracts() != nil || len(none.Locks()) != 0 {
		t.Error("a missing binding must have no contracts and no locks")
	}
	b := &Binding{Component: Component{ID: "BigThing"}}
	if got := b.Locks()["repo.name"]; got != "big-thing" {
		t.Errorf("the name from the id is %q", got)
	}
}

func TestSkeletons(t *testing.T) {
	for protocol, want := range map[string]string{
		"protobuf": "package order_events.v1;", "jsonschema": `"title": "order-events"`, "openapi": "version: 0.1.0",
	} {
		b := &Binding{Component: Component{Exposes: []Interface{{Name: "order-events", Protocol: protocol}}}}
		if got := b.Contracts()[0]; !strings.Contains(got.Content, want) || got.File != "order-events"+Protocols[protocol] {
			t.Errorf("%s: %+v", protocol, got)
		}
	}
}

const head = "api_version: asdlc.dev/v1\nkind: SystemModel\nid: m\nversion: 1.0.0\n"

func TestValidation(t *testing.T) {
	iface := func(v string) string { return head + "components: [{id: A, exposes: [" + v + "]}]" }
	for want, text := range map[string]string{
		"kind is":              "api_version: asdlc.dev/v1\nkind: Other\n",
		"needs an id":          "api_version: asdlc.dev/v1\nkind: SystemModel\nversion: 1.0.0\n",
		"requirement id":       head + "requirements: [{id: R, text: a}, {id: R, text: b}]",
		"component id":         head + "components: [{id: A}, {id: A}]",
		"unknown requirement":  head + "components: [{id: A, requirements: [R9]}]",
		"is not an identifier": iface("{id: 1x, name: abc, protocol: openapi}"),
		"interface I name":     iface("{id: I, name: '../x', protocol: openapi}"),
		"unknown protocol":     iface("{id: I, name: abc, protocol: soap}"),
		"invalid operation":    iface("{id: I, name: abc, protocol: openapi, operations: [{id: op, method: GET, path: '/a b'}]}"),
		"is repeated":          iface("{id: I, name: abc, protocol: openapi}, {id: J, name: abc, protocol: openapi}"),
		"import":               head + "nope: 1",
	} {
		if _, err := load(t, "m.yaml", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := load(t, "m.txt", "x"); err == nil || !strings.Contains(err.Error(), "no importer recognizes") {
		t.Errorf("got %v", err)
	}
	if _, err := Load(t.Context(), "missing.yaml", Builtin()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}

func contractModel(ref string) string {
	return head + "components: [{id: A, exposes: [{id: I, name: abc, protocol: openapi, contract_ref: '" + ref + "'}]}]"
}

func TestContractFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "api.yaml", "openapi: 3.1.0\n")
	m, err := Load(t.Context(), "file://"+write(t, dir, "m.yaml", contractModel("api.yaml")), Builtin())
	if err != nil || m.Model.Components[0].Exposes[0].Contract != "openapi: 3.1.0\n" {
		t.Fatalf("got %+v, %v", m, err)
	}
	for ref, want := range map[string]string{"missing.yaml": "no such file", "../m.yaml": "must stay inside", "/etc/passwd": "must stay inside"} {
		if _, err := load(t, "m.yaml", contractModel(ref)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestLoadOverHTTP(t *testing.T) {
	big := strings.Repeat("#", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models/m.yaml":
			_, _ = w.Write([]byte(contractModel("sub/api.yaml")))
		case "/models/sub/api.yaml":
			_, _ = w.Write([]byte("openapi: 3.1.0\n"))
		case "/big.yaml":
			for range 65 {
				_, _ = w.Write([]byte(big))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	m, err := Load(t.Context(), srv.URL+"/models/m.yaml", Builtin())
	if err != nil || m.Model.Components[0].Exposes[0].Contract == "" {
		t.Fatalf("got %+v, %v", m, err)
	}
	for path, want := range map[string]string{"/none.yaml": "404", "/big.yaml": "larger than"} {
		if _, err := Load(t.Context(), srv.URL+path, Builtin()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	srv.Close()
	if _, err := Load(t.Context(), srv.URL+"/models/m.yaml", Builtin()); err == nil {
		t.Error("a closed server was accepted")
	}
	if _, err := Load(t.Context(), "http://bad host/m.yaml", Builtin()); err == nil {
		t.Error("a bad URL was accepted")
	}
	if _, err := sibling("http://bad host/m.yaml", "a.yaml"); err == nil {
		t.Error("a bad base URL was accepted")
	}
}

func TestEncodedContractPathStaysInside(t *testing.T) {
	got, err := sibling("https://example.com/models/m.yaml", "%2e%2e/secret.yaml")
	if err != nil || got != "https://example.com/models/%252e%252e/secret.yaml" {
		t.Errorf("got %q, %v", got, err)
	}
}

const sysml = `[
 {"@id":"p","@type":"Package","declaredName":"Payments"},
 {"@id":"v","@type":"AttributeUsage","declaredName":"version","value":"1.4.0","owner":{"@id":"p"}},
 {"@id":"r1","@type":"RequirementUsage","declaredShortName":"SR-1","declaredName":"fast","text":["Be","fast"],"owner":{"@id":"p"}},
 {"@id":"r2","@type":"RequirementUsage","declaredName":"SR-2","owner":{"@id":"p"}},
 {"@id":"a","@type":"PartUsage","declaredName":"FraudAgent","owner":{"@id":"p"}},
 {"@id":"a1","@type":"AttributeUsage","declaredName":"component_type","owner":{"@id":"a"}},
 {"@id":"a1v","@type":"LiteralString","value":"agent-service","owner":{"@id":"a1"}},
 {"@id":"a2","@type":"AttributeUsage","declaredName":"owner_squad","value":"risk","owner":{"@id":"a"}},
 {"@id":"ad","@type":"Documentation","body":" Scores payments. ","owner":{"@id":"a"}},
 {"@id":"ap","@type":"PortUsage","declaredShortName":"IF-1","declaredName":"PaymentScoring","direction":"out","owner":{"@id":"a"}},
 {"@id":"op","@type":"ActionUsage","declaredName":"score","owner":{"@id":"ap"}},
 {"@id":"o1","@type":"AttributeUsage","declaredName":"method","value":"post","owner":{"@id":"op"}},
 {"@id":"o2","@type":"AttributeUsage","declaredName":"path","value":"/score","owner":{"@id":"op"}},
 {"@id":"o3","@type":"AttributeUsage","declaredName":"none","owner":{"@id":"ap"}},
 {"@id":"in","@type":"PortUsage","declaredName":"LedgerEvents","direction":"in","owner":{"@id":"a"}},
 {"@id":"i1","@type":"AttributeUsage","declaredName":"protocol","value":"asyncapi","owner":{"@id":"in"}},
 {"@id":"n","@type":"ConstraintUsage","declaredName":"NFR-1","owner":{"@id":"a"}},
 {"@id":"n1","@type":"AttributeUsage","declaredName":"category","value":"latency","owner":{"@id":"n"}},
 {"@id":"b","@type":"PartUsage","declaredName":"Ledger","owner":{"@id":"p"}},
 {"@id":"b1","@type":"AttributeUsage","declaredName":"component_type","value":"api-service","owner":{"@id":"b"}},
 {"@id":"b2","@type":"AttributeUsage","declaredName":"bounded_context","value":"ledger","owner":{"@id":"b"}},
 {"@id":"x","@type":"PartUsage","declaredName":"NotAComponent"},
 {"@id":"s","@type":"SatisfyRequirementUsage","satisfiedRequirement":{"@id":"r1"},"satisfyingFeature":{"@id":"a"}},
 {"@id":"d","@type":"Dependency","client":[{"@id":"a"},{"@id":"x"}],"supplier":[{"@id":"b"}]}
]`

func TestSysML(t *testing.T) {
	m, err := load(t, "m.json", sysml)
	if err != nil {
		t.Fatal(err)
	}
	if m.Format != "sysml-v2" || m.Model.ID != "payments" || m.Model.Version != "1.4.0" || len(m.Model.Components) != 2 {
		t.Fatalf("got %+v", m.Model)
	}
	if m.Model.Requirements[0].Text != "Be fast" || m.Model.Requirements[1].Text != "SR-2" {
		t.Errorf("requirements are %+v", m.Model.Requirements)
	}
	want := Component{
		ID: "fraud-agent", Name: "fraud-agent", Description: "Scores payments.", Type: "agent-service", BoundedContext: "payments",
		OwnerSquad: "risk", Requirements: []string{"SR-1"}, DependsOn: []string{"ledger"}, NFRs: []NFR{{ID: "NFR-1", Category: "latency"}},
		Exposes:  []Interface{{ID: "IF-1", Name: "payment-scoring", Protocol: "openapi", Operations: []Operation{{"score", "POST", "/score"}}}},
		Consumes: []Interface{{ID: "LedgerEvents", Name: "ledger-events", Protocol: "asyncapi"}},
	}
	if got := m.Model.Components[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if _, err := load(t, "m.json", `{"elements":`+sysml+`}`); err != nil {
		t.Errorf("the wrapped form was refused: %v", err)
	}
}

func TestSysMLErrors(t *testing.T) {
	for want, text := range map[string]string{
		"invalid character":            `["@type" x`,
		"looking for beginning":        `{"@type": x`,
		"no part has a component_type": `[{"@id":"p","@type":"Package"}]`,
		"must read":                    strings.Replace(sysml, `"value":"/score",`, "", 1),
	} {
		if _, err := load(t, "m.json", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

const dsl = `/* A comment
over two lines */ workspace "Payments" "Demo" {
  !identifiers hierarchical
  // comment
  # comment
  properties {
    asdlc.version 2.0.0
    "asdlc.requirement.SR-1" "Be fast"
  }
  model {
    analyst = person "Analyst"
    sys = softwareSystem "Payments" {
      /* one line */ ledger = container "Ledger" "Stores payments"
      group "Risk" {
        agent = container "Fraud Agent" {
          description "Scores payments"
          technology "Python"
          tags "a" {
          }
          properties {
            other.key ignored
            asdlc.type agent-service
            asdlc.owner_squad risk
            asdlc.architect @acme
            asdlc.requirements "SR-1, "
            asdlc.nfr.NFR-1 "latency: p95 300 ms"
            asdlc.exposes.payment-scoring openapi:1.0.0
            asdlc.operations.payment-scoring "score POST /score"
            asdlc.consumes.ledger-events asyncapi:1.2.0
          }
          -> ledger "Reads"
        }
        other = container "Other" {
          properties {
            asdlc.bounded_context elsewhere
          }
        }
      }
    }
    analyst -> agent "Uses"
    agent -> ledger "Reads again" {
    }
    agent -> mail "Sends"
    agent ->
  }
  views {
    systemContext sys {
      include *
    }
  }
}
`

func TestStructurizr(t *testing.T) {
	m, err := load(t, "m.dsl", dsl)
	if err != nil {
		t.Fatal(err)
	}
	if m.Format != "structurizr" || m.Model.ID != "payments" || m.Model.Version != "2.0.0" || len(m.Model.Requirements) != 1 || len(m.Model.Components) != 3 {
		t.Fatalf("got %+v", m.Model)
	}
	want := Component{
		ID: "agent", Name: "fraud-agent", Description: "Scores payments", Type: "agent-service", BoundedContext: "risk", OwnerSquad: "risk",
		Architect: "@acme", Requirements: []string{"SR-1"}, DependsOn: []string{"ledger", "mail"},
		NFRs:     []NFR{{"NFR-1", "latency", "p95 300 ms"}},
		Exposes:  []Interface{{ID: "IF-PAYMENT-SCORING", Name: "payment-scoring", Protocol: "openapi", Version: "1.0.0", Operations: []Operation{{"score", "POST", "/score"}}}},
		Consumes: []Interface{{ID: "IF-LEDGER-EVENTS", Name: "ledger-events", Protocol: "asyncapi", Version: "1.2.0"}},
	}
	if got := m.Model.Components[1]; !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestStructurizrErrors(t *testing.T) {
	container := func(p string) string { return "workspace {\nc = container \"C\" {\nproperties {\n" + p + "\n}\n}\n}" }
	for want, text := range map[string]string{
		"unexpected }":              "}",
		"needs a keyword":           "{",
		"needs a name and a value":  container("a"),
		"is not closed":             "workspace {",
		"a quote is not closed":     `workspace "a`,
		"no containers":             "workspace {\n}",
		"unknown property":          container("asdlc.colour blue"),
		"operation \"x\" must read": container("asdlc.exposes.abc openapi\nasdlc.operations.abc x"),
	} {
		if _, err := load(t, "m.dsl", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	var i structurizrImporter
	if _, err := i.Import(context.Background(), "", []byte("/* never closed")); err == nil {
		t.Error("an empty workspace was accepted")
	}
}
