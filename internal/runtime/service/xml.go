package service

import (
	"encoding/xml"
	"strings"
)

// TASK_NS is the Windows Task Scheduler XML namespace.
const TASK_NS = "http://schemas.microsoft.com/windows/2004/02/mit/task"

// DAEMON_TASK_NAME is the Windows Scheduled Task name for the umbrella daemon.
const DAEMON_TASK_NAME = "asi-daemon"

// DAEMON_WATCHDOG_TASK_NAME is the Windows Scheduled Task name for the
// watchdog that periodically restarts DAEMON_TASK_NAME if it has stopped.
const DAEMON_WATCHDOG_TASK_NAME = "asi-daemon-watchdog"

// taskXMLDoc represents the root of a Task Scheduler XML document.
// Used by tests to verify XML structure.
type taskXMLDoc struct {
	XMLName          xml.Name   `xml:"Task"`
	RegistrationInfo regInfo    `xml:"RegistrationInfo"`
	Triggers         triggers   `xml:"Triggers"`
	Principal        principal  `xml:"Principals>Principal"`
	Settings         settings   `xml:"Settings"`
	Exec             execAction `xml:"Actions>Exec"`
}

type regInfo struct {
	Description string `xml:"Description"`
}

type triggers struct {
	LogonTrigger logonTrigger `xml:"LogonTrigger"`
}

type logonTrigger struct {
	Enabled bool   `xml:"Enabled"`
	UserID  string `xml:"UserId"`
}

type principal struct {
	UserID    string `xml:"UserId"`
	LogonType string `xml:"LogonType"`
	RunLevel  string `xml:"RunLevel"`
}

type settings struct {
	MultipleInstances  string        `xml:"MultipleInstancesPolicy"`
	DisallowBatteries  bool          `xml:"DisallowStartIfOnBatteries"`
	StopBatteries      bool          `xml:"StopIfGoingOnBatteries"`
	AllowHardTerminate bool          `xml:"AllowHardTerminate"`
	StartWhenAvailable bool          `xml:"StartWhenAvailable"`
	Enabled            bool          `xml:"Enabled"`
	RunOnlyNetwork     bool          `xml:"RunOnlyIfNetworkAvailable"`
	ExecutionTimeLimit string        `xml:"ExecutionTimeLimit"`
	Priority           int           `xml:"Priority"`
	RestartOnFailure   *restartOnFtl `xml:"RestartOnFailure"`
}

type restartOnFtl struct {
	Interval string `xml:"Interval"`
	Count    int    `xml:"Count"`
}

type execAction struct {
	Command   string `xml:"Command"`
	Arguments string `xml:"Arguments"`
	WorkDir   string `xml:"WorkingDirectory"`
}

// _esc XML-escapes a string for safe embedding in XML.
func _esc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
