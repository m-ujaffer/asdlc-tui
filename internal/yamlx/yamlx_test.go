package yamlx

import (
	"strings"
	"testing"
)

type doc struct {
	Header `yaml:",inline"`
	Name   string `yaml:"name"`
}

func TestDecodeStrict(t *testing.T) {
	var d doc
	if err := DecodeStrict([]byte("api_version: asdlc.dev/v1\nkind: Doc\nname: a\n"), &d); err != nil || d.Name != "a" {
		t.Fatalf("got %+v, %v", d, err)
	}
	if err := d.Check("Doc"); err != nil {
		t.Error(err)
	}
	for text, want := range map[string]string{"": "empty", "nam: a": "nam", ":\n\t-": ""} {
		if err := DecodeStrict([]byte(text), &doc{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v, want an error with %q", text, err, want)
		}
	}
}

func TestCheck(t *testing.T) {
	if err := NewHeader("Doc").Check("Other"); err == nil {
		t.Error("another kind was accepted")
	}
	if err := (Header{APIVersion: "v0", Kind: "Doc"}).Check("Doc"); err == nil {
		t.Error("another version was accepted")
	}
}

type broken struct{}

func (broken) MarshalYAML() (any, error) { return nil, errBroken }

var errBroken = strings.NewReader("").UnreadByte()

func TestMarshal(t *testing.T) {
	if got := string(Marshal(map[string]any{"a": map[string]int{"b": 1}})); got != "a:\n  b: 1\n" {
		t.Errorf("got %q", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("a value that cannot be encoded must panic")
		}
	}()
	Marshal(broken{})
}
