package main

import sys "os"

func helper() { sys.Exit(1) }

type local struct{}

func (local) Exit(int) {}

func main() {
	defer sys.Exit(1) // want "прямой вызов os.Exit"
	local{}.Exit(1)
	func() { sys.Exit(1) }()
	exit := sys.Exit
	exit(1)
}
