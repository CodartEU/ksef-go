package fa3

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	schemaFile  = "../../../testdata/fa3-schema.xsd"
	importedDir = "../../../testdata/xsd"
)

// checkSchema validates documents against the FA(3) schema with xmllint. It
// works offline: the catalog in testdata/xsd resolves the imported schemas.
func checkSchema(t *testing.T, docs ...[]byte) {
	t.Helper()

	xmllint, err := exec.LookPath("xmllint")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("xmllint is not installed (package libxml2-utils)")
		}
		t.Skip("xmllint is not installed")
	}
	catalog, err := filepath.Abs(filepath.Join(importedDir, "catalog.xml"))
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	args := slices.Grow([]string{"--nonet", "--noout", "--schema", schemaFile}, len(docs))
	for i, doc := range docs {
		file := filepath.Join(dir, fmt.Sprintf("%d.xml", i))
		if err = os.WriteFile(file, doc, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, file)
	}
	cmd := exec.CommandContext(t.Context(), xmllint, args...) //nolint:gosec // a tool with files of the test
	cmd.Env = append(os.Environ(), "XML_CATALOG_FILES="+catalog)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return
	}
	var problems []string
	for line := range strings.Lines(string(out)) {
		if !strings.HasSuffix(line, " validates\n") {
			problems = append(problems, line)
		}
	}
	t.Errorf("xmllint: %v\n%s", err, strings.Join(problems, ""))
	for i, doc := range docs {
		if bytes.Contains(out, fmt.Appendf(nil, "%d.xml fails to validate", i)) {
			t.Logf("%d.xml:\n%s", i, doc)
			break
		}
	}
}

func TestCheckSchema_RefusesInvalidXML(t *testing.T) {
	if os.Getenv("FA3_EXPECT_INVALID") == "1" {
		checkSchema(t, []byte(`<Faktura xmlns="`+Namespace+`"/>`))
		return
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint is not installed")
	}
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$") //nolint:gosec // this test
	cmd.Env = append(os.Environ(), "FA3_EXPECT_INVALID=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("Missing child element(s)")) {
		t.Errorf("an empty invoice passed the schema check: %v\n%s", err, out)
	}
}

// -------------------------------------------------------------------------
// types.go against the schema
// -------------------------------------------------------------------------

// xsdNode is any element of a schema document.
type xsdNode struct {
	XMLName  xml.Name
	Name     string    `xml:"name,attr"`
	Type     string    `xml:"type,attr"`
	Base     string    `xml:"base,attr"`
	Value    string    `xml:"value,attr"`
	Min      string    `xml:"minOccurs,attr"`
	Max      string    `xml:"maxOccurs,attr"`
	Doc      string    `xml:"annotation>documentation"`
	Children []xsdNode `xml:",any"`
}

func (n *xsdNode) child(names ...string) *xsdNode {
	for i := range n.Children {
		for _, name := range names {
			if n.Children[i].XMLName.Local == name {
				return &n.Children[i]
			}
		}
	}
	return nil
}

func readSchema(t *testing.T, file string) *xsdNode {
	t.Helper()
	data, err := os.ReadFile(file) //nolint:gosec // in testdata
	if err != nil {
		t.Fatal(err)
	}
	var schema xsdNode
	if err := xml.Unmarshal(data, &schema); err != nil { //nolint:musttag // XMLName takes any element
		t.Fatalf("%s: %v", file, err)
	}
	return &schema
}

// member is what the schema says about one child element or attribute.
type member struct {
	name     string
	optional bool // may be missing, also because it is one side of a choice
	repeated bool
	attr     bool
	complex  *xsdNode // nil for simple types
}

// schemaTypes knows the named complex types of the schema.
type schemaTypes map[string]*xsdNode

func (s schemaTypes) members(t *testing.T, complexType *xsdNode) []member {
	t.Helper()
	var out []member
	var walk func(n *xsdNode, optional bool)
	walk = func(n *xsdNode, optional bool) {
		for i := range n.Children {
			c := &n.Children[i]
			mayMiss := optional || c.Min == "0"
			switch kind := c.XMLName.Local; kind {
			case "annotation":
			case "sequence", "choice":
				if c.Max != "" && c.Max != "1" {
					t.Fatalf("repeated %s is not supported", kind)
				}
				walk(c, mayMiss || kind == "choice")
			case "complexContent", "simpleContent":
				walk(c, mayMiss)
			case "extension":
				if base := s[c.Base]; base != nil {
					walk(base, mayMiss)
				} else {
					out = append(out, member{name: ",chardata"})
				}
				walk(c, mayMiss)
			case "attribute":
				out = append(out, member{name: c.Name, attr: true})
			case "element":
				m := member{name: c.Name, optional: mayMiss, repeated: c.Max != "" && c.Max != "1"}
				if m.complex = c.child("complexType"); m.complex == nil {
					m.complex = s[c.Type]
				} else if inner := s.members(t, m.complex); len(inner) == 1 && inner[0].name == ",chardata" {
					m.complex = nil // only text
				}
				out = append(out, m)
			default:
				t.Fatalf("schema has an unexpected %s", kind)
			}
		}
	}
	walk(complexType, false)
	return out
}

// compare reports every difference between a struct and a complex type:
// names, order, missing or additional fields, optional and repeated ones.
func (s schemaTypes) compare(t *testing.T, path string, typ reflect.Type, complexType *xsdNode) {
	t.Helper()
	want := s.members(t, complexType)
	wantNames := make([]string, len(want))
	for i, m := range want {
		wantNames[i] = m.name
	}
	byName := map[string]reflect.StructField{}
	gotNames := make([]string, 0, len(want))
	for i := range typ.NumField() {
		f := typ.Field(i)
		if f.Name == "XMLName" {
			continue
		}
		tag := f.Tag.Get("xml")
		name, _, _ := strings.Cut(tag, ",")
		if tag == ",chardata" {
			name = tag
		}
		gotNames = append(gotNames, name)
		byName[name] = f
	}
	if !slices.Equal(wantNames, gotNames) {
		t.Errorf("%s (%s):\n  schema: %s\n  struct: %s", path, typ.Name(),
			strings.Join(wantNames, " "), strings.Join(gotNames, " "))
	}

	for _, m := range want {
		at := path + "/" + m.name
		f, ok := byName[m.name]
		if !ok {
			continue // reported above
		}
		tag := f.Tag.Get("xml")
		if got := strings.HasSuffix(tag, ",attr"); got != m.attr {
			t.Errorf("%s: attribute = %v, want %v", at, got, m.attr)
		}
		if got, want := strings.HasSuffix(tag, ",omitempty"), m.optional; got != want {
			t.Errorf("%s: omitempty = %v, want %v", at, got, want)
		}
		inner := f.Type
		switch {
		case m.repeated && inner.Kind() != reflect.Slice:
			t.Errorf("%s: must be a slice, is %s", at, inner)
			continue
		case !m.repeated && m.optional && inner.Kind() != reflect.Pointer:
			t.Errorf("%s: must be a pointer, is %s", at, inner)
			continue
		case !m.repeated && !m.optional && (inner.Kind() == reflect.Pointer || inner.Kind() == reflect.Slice):
			t.Errorf("%s: is mandatory and single, but the field is %s", at, inner)
			continue
		case m.repeated || m.optional:
			inner = inner.Elem()
		}
		if got, want := inner.Kind() == reflect.Struct, m.complex != nil; got != want {
			t.Errorf("%s: field is %s, but complex type = %v", at, inner, want)
		} else if want {
			s.compare(t, at, inner, m.complex)
		}
	}
}

func TestTypes_MatchSchema(t *testing.T) {
	schema := readSchema(t, schemaFile)
	types := schemaTypes{}
	for i := range schema.Children {
		if c := &schema.Children[i]; c.XMLName.Local == "complexType" {
			types["tns:"+c.Name] = c
		}
	}
	root := schema.child("element")

	types.compare(t, root.Name, reflect.TypeFor[Faktura](), root.child("complexType"))
}

// -------------------------------------------------------------------------
// Reading generated XML
// -------------------------------------------------------------------------

// allElements returns the texts of the elements in doc by name, in order. The
// text of an element with children is blank.
func allElements(t *testing.T, doc []byte) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var text string
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			text = ""
		case xml.CharData:
			text += string(token)
		case xml.EndElement:
			out[token.Name.Local] = append(out[token.Name.Local], text)
			text = ""
		}
	}
}

func elements(t *testing.T, doc []byte, name string) []string {
	t.Helper()
	return allElements(t, doc)[name]
}

// wantElement checks the text of an element that occurs at most once. An empty
// want means that it must be missing.
func wantElement(t *testing.T, doc []byte, name, want string) {
	t.Helper()
	switch got := elements(t, doc, name); {
	case want == "" && len(got) != 0:
		t.Errorf("%s = %q, want none", name, got)
	case want != "" && (len(got) != 1 || got[0] != want):
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}
