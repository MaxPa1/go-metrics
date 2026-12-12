// Package buildinfo отвечает за единый формат вывода сведений о сборке агента и сервера.
package buildinfo

import "fmt"

func Print(version, date, commit string) {
	fmt.Printf("Build version: %s\nBuild date: %s\nBuild commit: %s\n",
		valueOrNA(version), valueOrNA(date), valueOrNA(commit))
}

func valueOrNA(value string) string {
	if value == "" {
		return "N/A"
	}
	return value
}
