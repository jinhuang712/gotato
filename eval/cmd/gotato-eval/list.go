package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/task"
)

// listCommand is list: it prints every task with its suites and purpose.
func listCommand(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(out)
	tasksIn := fs.String("tasks", "", "the folder of tasks (default eval/tasks of the repository)")
	extra := fs.String("extra-tasks", "", "a folder of more tasks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	tasks, err := loadTasks(currentRepo(), *tasksIn, *extra)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TASK\tSUITES\tLIMIT\tPURPOSE")
	for _, t := range tasks {
		fmt.Fprintf(w, "%s\t%s\t%ds\t%s\n", t.ID, strings.Join(t.Suites, ","), t.LimitSeconds, t.Purpose)
	}
	return w.Flush()
}

// loadTasks is the tasks of the folder named, or else of the repository, and
// those of the folder extra when it names one.
func loadTasks(r repo, named, extra string) ([]task.Task, error) {
	dir, err := r.folder(named, tasksDir)
	if err != nil {
		return nil, fmt.Errorf("the tasks: %w", err)
	}
	dirs := []string{dir}
	if extra != "" {
		dirs = append(dirs, extra)
	}
	return task.LoadAll(dirs...)
}
