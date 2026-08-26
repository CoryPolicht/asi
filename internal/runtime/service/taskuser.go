package service

import (
	"os"
	"strings"
)

// _currentUser returns the Windows-style user identity (DOMAIN\username).
// Falls back to getpass-style logic for non-Windows platforms.
//
//nolint:unused // called from service_windows.go (GOOS=windows build)
func _currentUser() string {
	domain := os.Getenv("USERDOMAIN")
	user := os.Getenv("USERNAME")
	if user == "" {
		user = os.Getenv("USER")
	}
	if user == "" {
		if h, err := os.Hostname(); err == nil {
			domain = h
		}
		if u := os.Getenv("USER"); u != "" {
			user = u
		}
	}
	if domain != "" && user != "" {
		return domain + "\\" + user
	}
	return user
}

// _buildWindowsArgs builds the Windows <Arguments> string from an args list.
//
// Task Scheduler passes <Arguments> directly to CreateProcess as a single
// string. Paths with spaces must be double-quoted; other tokens do not
// require quoting (no shell expansion occurs).
func _buildWindowsArgs(args []string) string {
	var parts []string
	for _, token := range args {
		if strings.ContainsRune(token, ' ') {
			parts = append(parts, `"`+token+`"`)
		} else {
			parts = append(parts, token)
		}
	}
	return strings.Join(parts, " ")
}
