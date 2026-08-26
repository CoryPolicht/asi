package service

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// SYSTEMD_UNIT_NAME is the Linux systemd user unit name.
const SYSTEMD_UNIT_NAME = "asi-daemon.service"

// LAUNCHD_LABEL is the macOS launchd plist label.
const LAUNCHD_LABEL = "com.asi.daemon"

// BuildSystemdUnit builds a systemd user service unit file.
//
// Combines daemonCmd and argsList into a properly shell-quoted ExecStart
// line so paths with spaces are handled correctly. Uses single-quote
// escaping (shlex-style) so no double-quotes appear in the output.
func BuildSystemdUnit(daemonCmd string, argsList []string) string {
	var parts []string
	parts = append(parts, shlexQuote(daemonCmd))
	for _, a := range argsList {
		parts = append(parts, shlexQuote(a))
	}
	execStart := strings.Join(parts, " ")
	return fmt.Sprintf(
		"[Unit]\n"+
			"Description=ASI umbrella daemon — runs all scheduled agents in-process\n"+
			"After=default.target\n"+
			"\n"+
			"[Service]\n"+
			"ExecStart=%s\n"+
			"Restart=on-failure\n"+
			"RestartSec=30\n"+
			"\n"+
			"[Install]\n"+
			"WantedBy=default.target\n",
		execStart,
	)
}

// shlexQuote shell-quotes a single token using single quotes.
// Inside the single-quoted string, any single quotes are escaped as '\”
// (end quote, escaped quote, start quote).
func shlexQuote(s string) string {
	if s == "" {
		return "''"
	}
	// Check if quoting is needed (space, tab, newline, or special chars).
	needsQuote := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\'' || r == '"' || r == '\\' || r == '!' || r == '#' || r == '$' || r == ';' || r == '&' || r == '|' || r == '(' || r == ')' || r == '<' || r == '>' || r == '`' || r == '~' || r == '?' || r == '*' {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return s
	}
	// Single-quote the string, escaping any embedded single quotes.
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		if r == '\'' {
			b.WriteString("'\\''")
		} else {
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// ---------------------------------------------------------------------------
// launchd plist types (minimal — only what we need to build/unmarshal)
// ---------------------------------------------------------------------------

// plistRoot is a minimal parser for the subset of plist we generate.
type plistRoot struct {
	XMLName xml.Name  `xml:"plist"`
	Dict    plistDict `xml:"dict"`
}

// In plist XML, <key> and its value element are SIBLINGS inside <dict>,
// so they cannot be modeled as nested structs. Keys and arrays are collected
// as parallel slices; the only <array> this builder emits is ProgramArguments.
type plistDict struct {
	Keys   []string     `xml:"key"`
	Arrays []plistArray `xml:"array"`
}

type plistArray struct {
	String []string `xml:"string"`
}

// programArguments returns the <string> values of the ProgramArguments array
// (the sole array in the generated plist), or nil when absent.
func (d plistDict) programArguments() []string {
	if len(d.Arrays) == 0 {
		return nil
	}
	return d.Arrays[0].String
}

// BuildLaunchdPlist builds a launchd plist for the umbrella daemon.
//
// Each token (daemonCmd and each element of argsList) is emitted as its own
// unquoted <string> element — launchd does not use a shell, so shell quoting
// must NOT appear in the plist values.
func BuildLaunchdPlist(daemonCmd string, argsList []string) string {
	var allTokens []string
	allTokens = append(allTokens, daemonCmd)
	allTokens = append(allTokens, argsList...)

	var progArgs strings.Builder
	for _, tok := range allTokens {
		progArgs.WriteString("        <string>")
		progArgs.WriteString(_esc(tok))
		progArgs.WriteString("</string>\n")
	}

	return fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8"?>`+"\n"+
			`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">`+"\n"+
			`<plist version="1.0">`+"\n"+
			`<dict>`+"\n"+
			`    <key>Label</key><string>%s</string>`+"\n"+
			`    <key>ProgramArguments</key>`+"\n"+
			`    <array>`+"\n"+
			`%s`+"\n"+
			`    </array>`+"\n"+
			`    <key>RunAtLoad</key><true/>`+"\n"+
			`    <key>KeepAlive</key><true/>`+"\n"+
			`    <key>ThrottleInterval</key><integer>30</integer>`+"\n"+
			`</dict>`+"\n"+
			`</plist>`+"\n",
		_esc(LAUNCHD_LABEL),
		progArgs.String(),
	)
}
