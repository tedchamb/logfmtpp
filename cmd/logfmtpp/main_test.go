package main

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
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

func TestRunLongPassthroughLines(t *testing.T) {
	line := strings.Repeat("x", 1<<20)
	var output strings.Builder
	if err := run(strings.NewReader(line+"\r\n\nnext\n"+line), &output); err != nil {
		t.Fatal(err)
	}
	if output.String() != line+"\n\nnext\n"+line+"\n" {
		t.Fatal("long lines, empty lines or line endings changed")
	}
}

func TestRunLongLogfmtRecord(t *testing.T) {
	value := strings.Repeat("two words ", 10000)
	input := `Timestamp=now message="` + value + `" tail=present`
	var output strings.Builder
	if err := run(strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	if !strings.Contains(got, colorStr+value+colorReset) ||
		!strings.Contains(got, colorStr+"present"+colorReset) {
		t.Fatal("missing long quoted value or following field")
	}
}

func TestRunReportsReadErrorAfterData(t *testing.T) {
	want := errors.New("input failed")
	source := io.MultiReader(strings.NewReader("first\nlast"), iotest.ErrReader(want))
	var output strings.Builder
	if err := run(source, &output); !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
	if got := output.String(); got != "first\nlast\n" {
		t.Fatalf("unexpected output before read error: %q", got)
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

func TestRunRendersSortedFields(t *testing.T) {
	var output strings.Builder
	input := "Timestamp=now z=old a=first service.name=skip z=last bad=\xff\xff\n"
	if err := run(strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	field := func(k, v string) string {
		return "\n    " + quote + colorKey + k + colorReset + quote + colon + " " +
			quote + colorStr + v + colorReset + quote
	}
	want := colorBrace + "{" + colorReset +
		field("Timestamp", "now") + comma + field("a", "first") + comma +
		field("bad", "\ufffd\ufffd") + comma + field("z", "last") +
		"\n" + colorBrace + "}" + colorReset + "\n"
	if output.String() != want {
		t.Fatalf("got %q, want %q", output.String(), want)
	}
}

func TestRunPreservesJSONNumbers(t *testing.T) {
	const input = `Timestamp=now data="{\"id\":9007199254740993,\"nested\":{\"n\":-9223372036854775809,\"rate\":1.20e+03},\"label\":\"9007199254740993\"}"`
	var output strings.Builder
	if err := run(strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		colorNum + "9007199254740993" + colorReset,
		colorNum + "-9223372036854775809" + colorReset,
		colorNum + "1.20e+03" + colorReset,
		quote + colorStr + "9007199254740993" + colorReset + quote,
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("output %q is missing %q", output.String(), want)
		}
	}
}

func TestWriteValueExpandsJSONArrays(t *testing.T) {
	var output strings.Builder
	input := `["a\tb",9007199254740993,true,null,{"items":[[false],[]]}]`
	if err := writeValue(&output, input, 0); err != nil {
		t.Fatal(err)
	}
	want := `[
    "a\tb",
    9007199254740993,
    true,
    null,
    {
        "items": [
            [
                false
            ],
            []
        ]
    }
]`
	plain := strings.NewReplacer(colorKey, "", colorStr, "", colorNum, "", colorBool, "",
		colorNull, "", colorBrace, "", colorReset, "").Replace(output.String())
	if plain != want {
		t.Fatalf("got:\n%s\nwant:\n%s", plain, want)
	}
	for _, part := range []string{colorStr + `a\tb`, colorKey + "items", colorNum + "9007199254740993", colorBrace + "["} {
		if !strings.Contains(output.String(), part+colorReset) {
			t.Errorf("missing colored token %q", part)
		}
	}
}

func TestWriteValueKeepsMalformedArraysAsText(t *testing.T) {
	for _, input := range []string{`[1,]`, `{"items":[1}`, `[1] [2]`} {
		var output strings.Builder
		if err := writeValue(&output, input, 1); err != nil {
			t.Fatal(err)
		}
		if want := quote + colorStr + input + colorReset + quote; output.String() != want {
			t.Errorf("got %q, want %q", output.String(), want)
		}
	}
}

func BenchmarkRun(b *testing.B) {
	const flat = `Timestamp=now level=info message="request served" request.id=12345 path=/health status=200 elapsed=0.034`
	for name, line := range map[string]string{
		"flat":   flat,
		"nested": flat + ` context="{\"method\":\"GET\",\"remote\":{\"port\":8080},\"ok\":true}"`,
	} {
		b.Run(name, func(b *testing.B) {
			input := strings.Repeat(line+"\n", 100)
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := run(strings.NewReader(input), io.Discard); err != nil {
					b.Fatal(err)
				}
			}
		})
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

func TestFormatRecordEscapesInputControlCharacters(t *testing.T) {
	var output strings.Builder
	input := map[string]string{"a\tb": "c\nd", "nested": `{"e\tf":"g\nh"}`, "plain": "{incomplete"}
	if err := formatRecord(&output, input); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	for _, want := range []string{
		colorKey + `a\tb` + colorReset,
		colorStr + `c\nd` + colorReset,
		colorKey + `e\tf` + colorReset,
		colorStr + `g\nh` + colorReset,
		colorStr + "{incomplete" + colorReset,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q is missing %q", got, want)
		}
	}
}
