package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

type recordWrites []string

func (writes *recordWrites) Write(p []byte) (int, error) {
	*writes = append(*writes, string(p))
	return len(p), nil
}

func TestRunFlushesEachRecord(t *testing.T) {
	var writes recordWrites
	input := "before\tline\nTimestamp=now message=hello\nafter"
	if err := run(strings.NewReader(input), &writes); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 3 || writes[0] != "before\\tline\n" || writes[2] != "after\n" ||
		!strings.Contains(writes[1], colorStr+"hello"+colorReset) || !strings.HasSuffix(writes[1], "\n") {
		t.Fatalf("expected one ordered write per short record, got %q", writes)
	}
}

func TestRunReturnsFlushError(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	want := errors.New("output closed")
	reader.CloseWithError(want)
	if err := run(strings.NewReader("Timestamp=now\n"), writer); !errors.Is(err, want) {
		t.Fatalf("got %v; want %v", err, want)
	}
}

func TestTerminalText(t *testing.T) {
	for _, tt := range []struct {
		input, want string
	}{
		{"plain \"\\path\" caf\u00e9", "plain \"\\path\" caf\u00e9"},
		{"A\tB\x00C", `A\tB\x00C`},
		{"A\x1bB\rC\x7f", `A\x1bB\rC\x7f`},
		{"A\u0085B\u2028C\u2066D", `A\u0085B\u2028C\u2066D`},
		{"A\x9bB", `A\x9bB`},
	} {
		if got := terminalText(tt.input); got != tt.want {
			t.Errorf("terminalText(%q) = %q; want %q", tt.input, got, tt.want)
		}
	}
}

func TestFormatJsonEscapesInputControlCharacters(t *testing.T) {
	var output strings.Builder
	input := `{"a\tb":"c\nd","nested":"{\"e\\tf\":\"g\\nh\"}"}`
	if err := formatJson(strings.NewReader(input), &output, true); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	for _, want := range []string{
		colorKey + `a\tb` + colorReset,
		colorStr + `c\nd` + colorReset,
		colorKey + `e\tf` + colorReset,
		colorStr + `g\nh` + colorReset,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q is missing %q", got, want)
		}
	}
}
