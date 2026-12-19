package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-logfmt/logfmt"
)

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(source io.Reader, output io.Writer) error {
	fieldsToSkip := []string{
		"deployment.environment",
		"gh.sdk.name",
		"gh.sdk.version",
		"service.instance.id",
		"service.name",
		"telemetry.sdk.name",
	}

	reader := bufio.NewReader(source)
	writer := bufio.NewWriter(output)

	var readErr error
	for readErr == nil {
		var line string
		line, readErr = reader.ReadString('\n')
		if len(line) == 0 {
			break
		}
		input := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if strings.HasPrefix(input, "Timestamp=") {
			data := make(map[string]string)
			// The decoder's scanner needs room to read EOF after the last byte.
			dec := logfmt.NewDecoderSize(strings.NewReader(input), len(input)+1)
			for dec.ScanRecord() {
				for dec.ScanKeyval() {
					key := string(dec.Key())
					reportField := true
					for _, toSkip := range fieldsToSkip {
						if toSkip == key {
							reportField = false
							break
						}
					}
					if reportField {
						data[key] = string(dec.Value())
					}
				}
			}

			if err := dec.Err(); err != nil {
				if _, err := fmt.Fprintf(os.Stderr, "Error converting logfmt to JSON: %v\n", err); err != nil {
					return err
				}
			}

			if err := formatRecord(writer, data); err != nil {
				return fmt.Errorf("writing record: %w", err)
			}
		} else if _, err := fmt.Fprintln(writer, terminalText(input)); err != nil {
			return fmt.Errorf("writing record: %w", err)
		}
		// A live stream may not deliver another line for a long time.
		if err := writer.Flush(); err != nil {
			return fmt.Errorf("flushing record: %w", err)
		}
	}

	if readErr != io.EOF {
		return fmt.Errorf("Error reading input: %w", readErr)
	}
	return nil
}

const (
	colorKey   = "\033[36m"   // Regular Cyan for keys
	colorStr   = "\033[1;92m" // Bright Green for string values
	colorNum   = "\033[1;93m" // Bright Yellow for numbers
	colorBool  = "\033[1;95m" // Bright Magenta for booleans
	colorNull  = "\033[1;91m" // Bright Red for null
	colorBrace = "\033[37m"   // Regular White for braces/brackets
	colorReset = "\033[0m"    // Reset color
)

var quote = colorBrace + "\"" + colorReset
var colon = colorBrace + ":" + colorReset
var comma = colorBrace + "," + colorReset

func formatRecord(writer io.Writer, data map[string]string) error {
	if _, err := io.WriteString(writer, colorBrace+"{"+colorReset); err != nil {
		return err
	}
	for i, key := range slices.Sorted(maps.Keys(data)) {
		if err := writeKey(writer, key, 1, i > 0); err != nil {
			return err
		}
		value := data[key]
		if !utf8.ValidString(value) {
			// Match encoding/json's replacement of each invalid input byte.
			value = string([]rune(value))
		}
		if err := writeValue(writer, value, 1); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n"+colorBrace+"}"+colorReset+"\n")
	return err
}

const indent = "    "

func writeKey(writer io.Writer, key string, depth int, afterValue bool) error {
	if afterValue {
		if _, err := io.WriteString(writer, comma); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(writer, "\n%s%s%s%s%s%s%s ", strings.Repeat(indent, depth), quote, colorKey, terminalText(key), colorReset, quote, colon)
	return err
}

func writeValue(writer io.Writer, value string, depth int) error {
	// Validate the whole value before streaming any part of the expansion.
	if (strings.HasPrefix(value, "{") || strings.HasPrefix(value, "[")) && json.Valid([]byte(value)) {
		decoder := json.NewDecoder(strings.NewReader(value))
		decoder.UseNumber()
		return writeJSONValue(writer, decoder, depth)
	}
	_, err := fmt.Fprintf(writer, "%s%s%s%s%s", quote, colorStr, terminalText(value), colorReset, quote)
	return err
}

func writeJSONValue(writer io.Writer, decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch v := token.(type) {
	case json.Delim:
		return writeJSONContainer(writer, decoder, v, depth)
	case string:
		return writeValue(writer, v, depth)
	case json.Number:
		_, err = fmt.Fprintf(writer, "%s%s%s", colorNum, v, colorReset)
	case bool:
		_, err = fmt.Fprintf(writer, "%s%t%s", colorBool, v, colorReset)
	case nil:
		_, err = io.WriteString(writer, colorNull+"null"+colorReset)
	default:
		return fmt.Errorf("unexpected JSON token %T", token)
	}
	return err
}

func writeJSONContainer(writer io.Writer, decoder *json.Decoder, open json.Delim, depth int) error {
	if _, err := fmt.Fprintf(writer, "%s%s%s", colorBrace, open, colorReset); err != nil {
		return err
	}
	// Bound whitespace growth for deeply nested input, not the values displayed.
	childDepth := min(depth+1, 64)
	first := true
	for decoder.More() {
		if open == '{' {
			token, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok {
				return fmt.Errorf("unexpected JSON object key %T", token)
			}
			if err := writeKey(writer, key, childDepth, !first); err != nil {
				return err
			}
		} else {
			separator := ""
			if !first {
				separator = comma
			}
			if _, err := fmt.Fprintf(writer, "%s\n%s", separator, strings.Repeat(indent, childDepth)); err != nil {
				return err
			}
		}
		if err := writeJSONValue(writer, decoder, childDepth); err != nil {
			return err
		}
		first = false
	}
	closeToken, err := decoder.Token()
	if err != nil {
		return err
	}
	if first && open == '[' {
		_, err = io.WriteString(writer, colorBrace+"]"+colorReset)
		return err
	}
	_, err = fmt.Fprintf(writer, "\n%s%s%s%s", strings.Repeat(indent, depth), colorBrace, closeToken, colorReset)
	return err
}

func terminalText(s string) string {
	var escaped strings.Builder
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		unsafe := r < ' ' || r == 0x7f
		if r >= utf8.RuneSelf {
			unsafe = (r == utf8.RuneError && n == 1) || unicode.IsControl(r) ||
				unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp)
		}
		if unsafe {
			escaped.WriteString(s[start:i])
			quoted := strconv.Quote(s[i : i+n])
			escaped.WriteString(quoted[1 : len(quoted)-1])
			start = i + n
		}
		i += n
	}
	if start == 0 {
		return s
	}
	escaped.WriteString(s[start:])
	return escaped.String()
}

func escapeJSON(input string) (string, error) {
	// Use json.Marshal to escape special characters
	escapedBytes, err := json.Marshal(input)
	if err != nil {
		return "", err
	}

	// Marshal wraps the string in quotes; remove them
	escapedString := string(escapedBytes[1 : len(escapedBytes)-1])
	return escapedString, nil
}
