package app

import "testing"

func TestCheckDBWithoutDatabase(t *testing.T) {
	var app App
	if err := app.CheckDB(t.Context()); err == nil {
		t.Fatal("CheckDB without a database returned nil")
	}
}
