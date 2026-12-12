package main

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
)

func TestGenerate(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GOWORK", "off")
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/sample\n\ngo 1.26\n")
	if err := os.Mkdir("nested", 0o755); err != nil {
		t.Fatal(err)
	}
	write("nested/box.go", "package nested\n// generate:reset\ntype Link[T any] struct { Target T }\n")
	write("sample.go", `package sample
import "example.org/sample/nested"
type (
	// generate:reset
	Child struct { Name string }
)
// generate:reset
type Parent struct { Child *Child; Items []int; Counts map[int]int }
// generate:reset
type Box[T any] struct { Value T }
// generate:reset
type Node struct { Data nested.Link[*int] }
func reuse(p *Parent) { p.Reset() }
`)
	write("sample_test.go", `package sample
import "testing"
func TestGeneratedMethod(t *testing.T) {
	child := &Child{Name: "abc"}
	items := []int{1}
	counts := map[int]int{1: 1}
	p := Parent{child, items, counts}
	p.Reset()
	if p.Child != child || child.Name != "" || len(p.Items) != 0 ||
		cap(p.Items) != 1 || &p.Items[:1][0] != &items[0] || p.Counts == nil || len(counts) != 0 {
		t.Fatalf("неожиданный результат Reset: %+v", p)
	}
}
func TestTypeParameter(t *testing.T) {
	var empty *Node
	empty.Reset()
	n := 42
	var node Node
	node.Data.Target = &n
	node.Reset()
	if node.Data.Target != &n || n != 0 { t.Fatal("неверный сброс по указателю") }
	number := Box[int]{42}
	number.Reset()
	items := []int{1, 2}
	slice := Box[*[]int]{&items}
	slice.Reset()
	counts := map[string]int{"x": 1}
	table := Box[map[string]int]{counts}
	table.Reset()
	if number.Value != 0 || slice.Value != &items || len(items) != 0 || cap(items) != 2 ||
		table.Value == nil || len(counts) != 0 {
		t.Fatal("неверный сброс параметра типа")
	}
}
`)
	if err := generate(); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("go", "test", ".").CombinedOutput(); err != nil {
		t.Fatalf("проверка сгенерированного метода: %v\n%s", err, output)
	}
	source, err := os.ReadFile("reset.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	write("reset.gen.go", string(bytes.ReplaceAll(source, []byte("\n"), []byte("\r\n"))))
	write("sample.go", "package sample\n")
	if err := generate(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("reset.gen.go"); !os.IsNotExist(err) {
		t.Fatalf("ожидалось удаление устаревшего файла, результат Stat: %v", err)
	}
}
