package main

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
)

// encoding/json reads every lone surrogate as U+FFFD, so two different ids would arrive as one.
func TestARequestEscapingALoneSurrogateIsRefused(t *testing.T) {
	directory, err := ioutil.TempDir("", "packvium")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(directory)
	input := filepath.Join(directory, "request.json")
	request := `{"items":[{"id":"\udc01","dimensions":{"length":1,"width":1,"height":1}},` +
		`{"id":"\udc02","dimensions":{"length":1,"width":1,"height":1}}],` +
		`"containers":[{"id":"box","inner_dimensions":{"length":30,"width":30,"height":30}}]}`
	if err := ioutil.WriteFile(input, []byte(request), 0o600); err != nil {
		t.Fatal(err)
	}
	err = run(input, filepath.Join(directory, "result.json"))
	if err == nil || err.Error() != "input carries a lone UTF-16 surrogate" {
		t.Fatalf("got %v", err)
	}
}
