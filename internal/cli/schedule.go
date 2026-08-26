package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/runtime/daemon"
	"github.com/corypolicht/asi/internal/runtime/exec"
	"github.com/corypolicht/asi/internal/runtime/service"
	"github.com/corypolicht/asi/internal/runtime/store"
	"github.com/spf13/cobra"
)

var (
	schedAgent        string
	schedName         string
	schedKind         string
	schedAt           string
	schedInterval     int
	schedStartHour    int
	schedEndHour      int
	schedDays         string
	schedNoPlan       bool
	schedPlannerModel string
	schedSettingsPath string
	schedRunId        string
	schedRunSettings  string
	schedRunDebug     bool
)

var scheduleCmd = &cobra.Command{
	Use:   "schedule [create|list|remove|run]",
	Short: "Manage recurring schedule tasks",
	Long:  "Creates, lists, removes, or executes recurring agent schedules.",
}

var scheduleCreateCmd = &cobra.Command{
	Use:   "create [request]",
	Short: "Create and register a scheduled agent",
	Run: func(cmd *cobra.Command, args []string) {
		request := ""
		if len(args) > 0 {
			request = strings.Join(args, " ")
		}

		// Load settings
		var sp *string
		if schedSettingsPath != "" {
			sp = &schedSettingsPath
		}
		settings, err := store.LoadSettings(sp)
		if err != nil {
			// fallback settings
			settings = map[string]any{
				"claude": map[string]any{
					"bin":             "claude",
					"extra_args_base": []any{"-p"},
				},
				"planner": map[string]any{
					"model":               "",
					"timeout_seconds":     60,
					"max_attempts":        3,
					"retry_delay_seconds": 5,
				},
				"defaults": map[string]any{
					"agent":            "qwen-35b-workhorse",
					"model":            "lm-qwen/qwen3.6-35b-a3b",
					"kind":             "daily",
					"at":               "08:00",
					"interval_minutes": 60,
					"start_hour":       8,
					"end_hour":         19,
					"days":             []any{"Mon", "Tue", "Wed", "Thu", "Fri"},
				},
			}
		}

		catalogRoot, _, _, err := resolvePaths()
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
		defaults, _ := settings["defaults"].(map[string]any)
		if defaults == nil {
			defaults = make(map[string]any)
		}

		planned := make(map[string]any)
		runPlanner := request != "" && !schedNoPlan && schedKind == "" && schedAt == "" && schedInterval == 0

		if runPlanner {
			// Run the planner agent
			planRes, err := exec.Plan(request, catalogRoot, nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Warning: planner agent failed: %v. Using request as prompt and falling back to default cadence.\n", err)
			} else {
				planned = planRes
			}
		}

		plannedSched, _ := planned["schedule"].(map[string]any)
		if plannedSched == nil {
			plannedSched = make(map[string]any)
		}

		// Resolve Kind
		kind := schedKind
		if kind == "" {
			kind, _ = plannedSched["kind"].(string)
		}
		if kind == "" {
			if dKind, ok := defaults["kind"].(string); ok {
				kind = dKind
			} else {
				kind = "daily"
			}
		}

		scheduleVal := map[string]any{"kind": kind}
		switch kind {
		case "interval":
			interval := schedInterval
			if interval == 0 {
				if val, ok := plannedSched["interval_minutes"].(float64); ok {
					interval = int(val)
				} else if val, ok := plannedSched["interval_minutes"].(int); ok {
					interval = val
				} else if dInt, ok := defaults["interval_minutes"].(float64); ok {
					interval = int(dInt)
				} else if dInt, ok := defaults["interval_minutes"].(int); ok {
					interval = dInt
				} else {
					interval = 60
				}
			}
			scheduleVal["interval_minutes"] = interval

			startHour := schedStartHour
			if !cmd.Flags().Changed("start-hour") {
				if val, ok := plannedSched["start_hour"].(float64); ok {
					startHour = int(val)
				} else if val, ok := plannedSched["start_hour"].(int); ok {
					startHour = val
				} else if dH, ok := defaults["start_hour"].(float64); ok {
					startHour = int(dH)
				} else if dH, ok := defaults["start_hour"].(int); ok {
					startHour = dH
				} else {
					startHour = 8
				}
			}
			scheduleVal["start_hour"] = startHour

			endHour := schedEndHour
			if !cmd.Flags().Changed("end-hour") {
				if val, ok := plannedSched["end_hour"].(float64); ok {
					endHour = int(val)
				} else if val, ok := plannedSched["end_hour"].(int); ok {
					endHour = val
				} else if dH, ok := defaults["end_hour"].(float64); ok {
					endHour = int(dH)
				} else if dH, ok := defaults["end_hour"].(int); ok {
					endHour = dH
				} else {
					endHour = 19
				}
			}
			scheduleVal["end_hour"] = endHour

		case "weekly":
			at := schedAt
			if at == "" {
				at, _ = plannedSched["at"].(string)
			}
			if at == "" {
				if dAt, ok := defaults["at"].(string); ok {
					at = dAt
				} else {
					at = "08:00"
				}
			}
			scheduleVal["at"] = at

			var days []any
			if schedDays != "" {
				for _, d := range strings.Split(schedDays, ",") {
					if cleanD := strings.TrimSpace(d); cleanD != "" {
						days = append(days, cleanD)
					}
				}
			} else if plannedDays, ok := plannedSched["days"].([]any); ok {
				days = plannedDays
			} else if dDays, ok := defaults["days"].([]any); ok {
				days = dDays
			} else {
				days = []any{"Mon", "Tue", "Wed", "Thu", "Fri"}
			}
			scheduleVal["days"] = days
		default: // daily
			at := schedAt
			if at == "" {
				at, _ = plannedSched["at"].(string)
			}
			if at == "" {
				if dAt, ok := defaults["at"].(string); ok {
					at = dAt
				} else {
					at = "08:00"
				}
			}
			scheduleVal["at"] = at
		}

		agent := schedAgent
		if agent == "" {
			agent, _ = planned["agent"].(string)
		}
		if agent == "" {
			if dAgent, ok := defaults["agent"].(string); ok {
				agent = dAgent
			} else {
				agent = "qwen-35b-workhorse"
			}
		}

		name := schedName
		if name == "" {
			name, _ = planned["name"].(string)
		}
		if name == "" {
			name = request
		}
		if name == "" {
			name = "schedule"
		}

		prompt := ""
		if plannedPrompt, ok := planned["prompt"].(string); ok {
			prompt = plannedPrompt
		} else {
			prompt = request
		}

		if prompt == "" {
			fmt.Fprintln(os.Stderr, "ERROR: no prompt: provide a request string, or --no-plan with an explicit prompt via --prompt")
			os.Exit(1)
		}

		definition := store.Definition{
			Name:     store.NormalizeName(name),
			Kind:     kind,
			Agent:    agent,
			Prompt:   prompt,
			Schedule: scheduleVal,
		}

		if dryRun { // global dryRun flag
			data, _ := json.MarshalIndent(definition, "", "  ")
			fmt.Println(string(data))
			fmt.Fprintln(os.Stderr, "\n[dry-run] no schedule written, no daemon registered.")
			return
		}

		storeDir := store.DefaultStoreDir()
		path, err := daemon.CreateSchedule(storeDir, definition)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to create schedule: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Saved schedule definition: %s\n", path)

		// Register the daemon service so it is active
		rc := service.Register("", nil)
		if rc != 0 {
			fmt.Fprintf(os.Stderr, "WARNING: asi-daemon service registration exited %d; definition saved but service may not be active.\n", rc)
		}
	},
}

var scheduleListCmd = &cobra.Command{
	Use:   "list",
	Short: "List registered schedules",
	Run: func(cmd *cobra.Command, args []string) {
		defs, err := daemon.ListSchedules(store.DefaultStoreDir())
		if err != nil || len(defs) == 0 {
			fmt.Println("No schedules registered.")
			return
		}
		for _, d := range defs {
			s := d.Schedule
			when := ""
			if s["kind"] == "interval" {
				when = fmt.Sprintf("every %vm %v:00-%v:00", s["interval_minutes"], s["start_hour"], s["end_hour"])
			} else {
				days := ""
				if ds, ok := s["days"].([]any); ok {
					var dsStrings []string
					for _, item := range ds {
						if str, ok := item.(string); ok {
							dsStrings = append(dsStrings, str)
						}
					}
					days = " " + strings.Join(dsStrings, ",")
				}
				when = fmt.Sprintf("%v %v%s", s["kind"], s["at"], days)
			}
			agentLabel := d.Agent
			if agentLabel == "" {
				agentLabel = "command"
			}
			fmt.Printf("  %-24s agent=%-18s %s\n", d.Name, agentLabel, strings.TrimSpace(when))
		}
	},
}

var scheduleRemoveCmd = &cobra.Command{
	Use:   "remove",
	Short: "Unregister a schedule",
	Run: func(cmd *cobra.Command, args []string) {
		if schedRunId == "" {
			fmt.Fprintln(os.Stderr, "Error: required flag \"--id\" not set")
			os.Exit(1)
		}
		storeDir := store.DefaultStoreDir()
		removed, err := daemon.RemoveSchedule(storeDir, schedRunId)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to delete schedule: %v\n", err)
			os.Exit(1)
		}
		if removed {
			fmt.Printf("Definition deleted: %s\n", schedRunId)
		} else {
			fmt.Printf("Definition not found: %s\n", schedRunId)
		}
	},
}

var scheduleRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Run a scheduled agent call in-process",
	Run: func(cmd *cobra.Command, args []string) {
		if schedRunId == "" {
			fmt.Fprintln(os.Stderr, "Error: required flag \"--id\" not set")
			os.Exit(1)
		}

		// Load settings
		var sp *string
		if schedRunSettings != "" {
			sp = &schedRunSettings
		}
		settings, err := store.LoadSettings(sp)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to load settings: %v\n", err)
			os.Exit(4)
		}

		// Load definition
		storeDir := store.DefaultStoreDir()
		definition, err := store.Load(storeDir, schedRunId)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to load definition: %v\n", err)
			os.Exit(2)
		}

		// Configure logger
		logCfg, _ := settings["logging"].(map[string]any)
		if logCfg == nil {
			logCfg = make(map[string]any)
		}
		level := "INFO"
		if schedRunDebug {
			level = "DEBUG"
		} else if l, ok := logCfg["level"].(string); ok {
			level = l
		}
		logDir := asihome.LogsDir()
		retainDays := 14
		if r, ok := logCfg["retain_days"].(float64); ok {
			retainDays = int(r)
		} else if r, ok := logCfg["retain_days"].(int); ok {
			retainDays = r
		}

		logger, err := daemon.ConfigureLogging(level, logDir, retainDays)
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARNING: logging setup failed: %v. Running with console logger.\n", err)
		}

		// Convert Definition struct to map[string]any for exec.RunDefinition
		defBytes, _ := json.Marshal(definition)
		var defMap map[string]any
		_ = json.Unmarshal(defBytes, &defMap)

		os.Exit(exec.RunDefinition(defMap, settings, logger))
	},
}

func init() {
	// Add subcommand relations
	scheduleCmd.AddCommand(scheduleCreateCmd)
	scheduleCmd.AddCommand(scheduleListCmd)
	scheduleCmd.AddCommand(scheduleRemoveCmd)
	scheduleCmd.AddCommand(scheduleRunCmd)

	// Create command flags
	scheduleCreateCmd.Flags().StringVar(&schedAgent, "agent", "", "Agent name (e.g. qwen-35b-workhorse)")
	scheduleCreateCmd.Flags().StringVar(&schedName, "name", "", "Schedule name override")
	scheduleCreateCmd.Flags().StringVar(&schedKind, "kind", "", "daily, weekly, or interval")
	scheduleCreateCmd.Flags().StringVar(&schedAt, "at", "", "HH:MM time")
	scheduleCreateCmd.Flags().IntVar(&schedInterval, "interval", 0, "Interval minutes")
	scheduleCreateCmd.Flags().IntVar(&schedStartHour, "start-hour", 8, "Start hour for interval")
	scheduleCreateCmd.Flags().IntVar(&schedEndHour, "end-hour", 19, "End hour for interval")
	scheduleCreateCmd.Flags().StringVar(&schedDays, "days", "", "Comma-separated days (Mon,Tue,...)")
	scheduleCreateCmd.Flags().BoolVar(&schedNoPlan, "no-plan", false, "Skip the planner; require explicit cadence")
	scheduleCreateCmd.Flags().StringVar(&schedPlannerModel, "planner-model", "", "Model override for planner")
	scheduleCreateCmd.Flags().StringVar(&schedSettingsPath, "settings", "", "Path to scheduler settings.json")

	// Remove command flags
	scheduleRemoveCmd.Flags().StringVar(&schedRunId, "id", "", "Schedule ID to remove (required)")

	// Run command flags
	scheduleRunCmd.Flags().StringVar(&schedRunId, "id", "", "Schedule ID to run (required)")
	scheduleRunCmd.Flags().StringVar(&schedRunSettings, "settings", "", "Path to settings.json")
	scheduleRunCmd.Flags().BoolVar(&schedRunDebug, "debug", false, "Force debug level logs")
}
