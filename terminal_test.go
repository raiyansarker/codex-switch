package main

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadKey(t *testing.T) {
	for _, test := range []struct {
		name string
		keys string
		want byte
	}{
		{"quick selection", "3", '3'},
		{"add", "A", 'A'},
		{"arrow up", "\x1b[A", 'k'},
		{"arrow down", "\x1b[B", 'j'},
		{"application cursor down", "\x1bOB", 'j'},
		{"enter", "\r", '\r'},
	} {
		t.Run(test.name, func(t *testing.T) {
			ui := terminal{input: bufio.NewReader(strings.NewReader(test.keys))}
			got, err := ui.readKey()
			if err != nil || got != test.want {
				t.Fatalf("readKey() = %q, %v; want %q", got, err, test.want)
			}
		})
	}
}
