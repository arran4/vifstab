package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"
)

type cliFixture struct {
	Args           []string
	HasFstab       bool
	Fstab          []byte
	Stdin          []byte
	Stdout         []byte
	Stderr         []byte
	Status         int
	HasCapture     bool
	Capture        []byte
	HasExpected    bool
	ExpectedFstab  []byte
	HasExpectedMod bool
	ExpectedMode   uint32
	BackupExpect   string // "", "present", "absent"
	Editor         bool
	EditorExit     string
	HasEditorWrite bool
	EditorWrite    []byte
	EditorAppend   []byte
}

func decodeEncodedSection(ext string, raw []byte) ([]byte, error) {
	switch ext {
	case ".txt":
		return append([]byte(nil), raw...), nil
	case ".quote":
		trimmed := strings.TrimSpace(string(raw))
		unquoted, err := strconv.Unquote(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid .quote encoding: %w", err)
		}
		return []byte(unquoted), nil
	case ".base64":
		cleaned := strings.Map(func(r rune) rune {
			switch r {
			case ' ', '\t', '\r', '\n':
				return -1
			default:
				return r
			}
		}, string(raw))
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("invalid .base64 encoding: %w", err)
		}
		return decoded, nil
	default:
		return nil, fmt.Errorf("unsupported stream extension %q", ext)
	}
}

func splitStreamName(name string) (base, ext string, ok bool) {
	dot := strings.IndexByte(name, '.')
	if dot < 0 {
		return name, "", false
	}
	return name[:dot], name[dot:], true
}

func parseCLIFixture(data []byte) (*cliFixture, error) {
	ar := txtar.Parse(data)
	out := &cliFixture{}
	seenExact := map[string]bool{}
	seenStream := map[string]string{}
	seenEditorWrite := false
	seenEditorAppend := false

	assignStream := func(base, name string, raw []byte) ([]byte, error) {
		_, ext, hasExt := splitStreamName(name)
		if !hasExt {
			return nil, fmt.Errorf("stream section %q must specify encoding extension (.txt, .quote, or .base64)", name)
		}
		if prev, exists := seenStream[base]; exists {
			return nil, fmt.Errorf("ambiguous duplicate encoding for %s: %q and %q", base, prev, name)
		}
		seenStream[base] = name
		return decodeEncodedSection(ext, raw)
	}

	for _, f := range ar.Files {
		if seenExact[f.Name] {
			return nil, fmt.Errorf("duplicate section %q", f.Name)
		}
		seenExact[f.Name] = true

		switch {
		case f.Name == "ARGS.json":
			dec := json.NewDecoder(bytes.NewReader(f.Data))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&out.Args); err != nil {
				return nil, fmt.Errorf("ARGS.json: %w", err)
			}
			if dec.More() {
				return nil, fmt.Errorf("ARGS.json: trailing data")
			}
		case f.Name == "STATUS":
			s := strings.TrimSpace(string(f.Data))
			code, err := strconv.Atoi(s)
			if err != nil || code < 0 {
				return nil, fmt.Errorf("invalid STATUS %q", string(f.Data))
			}
			out.Status = code
		case f.Name == "EDITOR":
			val := strings.TrimSpace(string(f.Data))
			switch val {
			case "yes":
				out.Editor = true
			case "no", "":
				out.Editor = false
			default:
				return nil, fmt.Errorf("invalid EDITOR value %q", val)
			}
		case f.Name == "EDITOR_EXIT":
			val := strings.TrimSpace(string(f.Data))
			if val != "" {
				if _, err := strconv.Atoi(val); err != nil {
					return nil, fmt.Errorf("invalid EDITOR_EXIT %q: %w", val, err)
				}
			}
			out.EditorExit = val
		case f.Name == "EXPECTED_MODE":
			val := strings.TrimSpace(string(f.Data))
			mode, err := strconv.ParseUint(val, 8, 32)
			if err != nil || mode > 07777 {
				return nil, fmt.Errorf("invalid EXPECTED_MODE %q", val)
			}
			out.ExpectedMode = uint32(mode)
			out.HasExpectedMod = true
		case f.Name == "BACKUP":
			val := strings.TrimSpace(string(f.Data))
			switch val {
			case "present", "absent":
				out.BackupExpect = val
			default:
				return nil, fmt.Errorf("invalid BACKUP value %q (want present or absent)", val)
			}
		default:
			base, _, _ := splitStreamName(f.Name)
			switch base {
			case "STDIN":
				b, err := assignStream("STDIN", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.Stdin = b
			case "STDOUT":
				b, err := assignStream("STDOUT", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.Stdout = b
			case "STDERR":
				b, err := assignStream("STDERR", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.Stderr = b
			case "CAPTURE":
				b, err := assignStream("CAPTURE", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.Capture = b
				out.HasCapture = true
			case "FSTAB":
				b, err := assignStream("FSTAB", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.Fstab = b
				out.HasFstab = true
			case "EXPECTED_FSTAB":
				b, err := assignStream("EXPECTED_FSTAB", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.ExpectedFstab = b
				out.HasExpected = true
			case "EDITOR_WRITE":
				if seenEditorAppend {
					return nil, fmt.Errorf("EDITOR_WRITE and EDITOR_APPEND cannot both be set")
				}
				b, err := assignStream("EDITOR_WRITE", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.EditorWrite = b
				out.HasEditorWrite = true
				seenEditorWrite = true
			case "EDITOR_APPEND":
				if seenEditorWrite {
					return nil, fmt.Errorf("EDITOR_WRITE and EDITOR_APPEND cannot both be set")
				}
				b, err := assignStream("EDITOR_APPEND", f.Name, f.Data)
				if err != nil {
					return nil, err
				}
				out.EditorAppend = b
				seenEditorAppend = true
			default:
				return nil, fmt.Errorf("unknown section %q", f.Name)
			}
		}
	}
	if !seenExact["ARGS.json"] {
		return nil, fmt.Errorf("missing required ARGS.json section")
	}
	return out, nil
}

func TestParseCLIFixtureStreamEncodingsAndValidation(t *testing.T) {
	t.Run("defaults missing streams empty and status zero", func(t *testing.T) {
		fx, err := parseCLIFixture([]byte("-- ARGS.json --\n[\"version\"]\n"))
		if err != nil {
			t.Fatal(err)
		}
		if fx.Status != 0 || len(fx.Stdin) != 0 || len(fx.Stdout) != 0 || len(fx.Stderr) != 0 {
			t.Fatalf("unexpected non-empty defaults: %+v", fx)
		}
	})

	t.Run("literal txt preserves trailing newline and empty exactness", func(t *testing.T) {
		fx, err := parseCLIFixture([]byte("-- ARGS.json --\n[\"format\"]\n-- STDIN.txt --\nline\n-- STDOUT.txt --\nline\n-- STDERR.txt --\n-- STATUS --\n2\n"))
		if err != nil {
			t.Fatal(err)
		}
		if fx.Status != 2 || string(fx.Stdin) != "line\n" || string(fx.Stdout) != "line\n" || string(fx.Stderr) != "" {
			t.Fatalf("unexpected decoded streams: %+v", fx)
		}
	})

	t.Run("quote preserves no final LF and binary escapes", func(t *testing.T) {
		fx, err := parseCLIFixture([]byte("-- ARGS.json --\n[\"verify\"]\n-- STDIN.quote --\n\"-- input/etc/fstab --\\n\"\n-- STDOUT.quote --\n\"no-newline\"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if string(fx.Stdin) != "-- input/etc/fstab --\n" || string(fx.Stdout) != "no-newline" {
			t.Fatalf("quote mismatch: stdin=%q stdout=%q", fx.Stdin, fx.Stdout)
		}
	})

	t.Run("base64 round trip for arbitrary binary bytes", func(t *testing.T) {
		fx, err := parseCLIFixture([]byte("-- ARGS.json --\n[\"verify\"]\n-- STDIN.base64 --\nAAEC/w==\n"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(fx.Stdin, []byte{0x00, 0x01, 0x02, 0xff}) {
			t.Fatalf("base64 mismatch: %x", fx.Stdin)
		}
	})

	t.Run("rejects duplicates unknown encodings and malformed sections", func(t *testing.T) {
		cases := map[string]string{
			"duplicate stream":        "-- ARGS.json --\n[]\n-- STDOUT.txt --\na\n-- STDOUT.quote --\n\"a\"\n",
			"missing extension":       "-- ARGS.json --\n[]\n-- STDOUT --\na\n",
			"json stream rejected":    "-- ARGS.json --\n[]\n-- STDOUT.json --\n\"a\"\n",
			"unknown extension":       "-- ARGS.json --\n[]\n-- STDOUT.yaml --\na\n",
			"unknown section":         "-- ARGS.json --\n[]\n-- BOGUS --\na\n",
			"bad quote":               "-- ARGS.json --\n[]\n-- STDOUT.quote --\nunquoted\n",
			"bad base64":              "-- ARGS.json --\n[]\n-- STDIN.base64 --\n!!!\n",
			"bad status":              "-- ARGS.json --\n[]\n-- STATUS --\nnot-int\n",
			"negative status":         "-- ARGS.json --\n[]\n-- STATUS --\n-1\n",
			"missing args":            "-- STDOUT.txt --\nok\n",
			"conflicting editor mode": "-- ARGS.json --\n[]\n-- EDITOR_WRITE.txt --\na\n-- EDITOR_APPEND.txt --\nb\n",
		}
		for name, raw := range cases {
			t.Run(name, func(t *testing.T) {
				if _, err := parseCLIFixture([]byte(raw)); err == nil {
					t.Fatalf("accepted invalid fixture %s", name)
				}
			})
		}
	})
}
