// Package yamlx holds the YAML conventions shared by every file format:
// strict decoding for files people write, and two-space output.
package yamlx

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

// APIVersion is the version string carried by every asdlc file.
const APIVersion = "asdlc.dev/v1"

// Header is embedded by every top-level document.
type Header struct {
	APIVersion string `yaml:"api_version" json:"api_version"`
	Kind       string `yaml:"kind" json:"kind"`
}

// NewHeader returns the header for a document kind.
func NewHeader(kind string) Header { return Header{APIVersion: APIVersion, Kind: kind} }

// Check verifies that the document is of the expected version and kind.
func (h Header) Check(kind string) error {
	if h.APIVersion != APIVersion {
		return fmt.Errorf("api_version is %q, want %q", h.APIVersion, APIVersion)
	}
	if h.Kind != kind {
		return fmt.Errorf("kind is %q, want %q", h.Kind, kind)
	}
	return nil
}

// DecodeStrict decodes a single document and rejects unknown fields.
func DecodeStrict(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("the file is empty")
		}
		return err
	}
	return nil
}

// Marshal encodes with two-space indentation. Every caller passes plain
// structs, maps or nodes, which the encoder cannot fail on.
func Marshal(v any) []byte {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		panic(fmt.Sprintf("yamlx: encoding %T: %v", v, err))
	}
	return buf.Bytes()
}
