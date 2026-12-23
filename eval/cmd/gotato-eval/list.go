package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jinhuang712/gotato/eval/task"
)

// bindList is list: it prints every task with its suites and purpose.
func bindList(fs *flag.FlagSet) action {
	var in taskFolders
	in.bind(fs)
	return func(_ context.Context, _ []string, out io.Writer) error {
		tasks, err := in.load(currentRepo())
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
}

// taskFolders are the folders a command takes its tasks from: the one named, or
// else the repository's, and a private one when extra names it.
type taskFolders struct{ named, extra string }

// bind declares the flags that name the folders.
func (f *taskFolders) bind(fs *flag.FlagSet) {
	fs.StringVar(&f.named, "tasks", "", "the `folder` of tasks (default eval/tasks of the repository)")
	fs.StringVar(&f.extra, "extra-tasks", "", "a `folder` of more tasks, in the same form")
}

// load is the tasks of the folders.
func (f *taskFolders) load(r repo) ([]task.Task, error) {
	dir, err := r.folder(f.named, tasksDir)
	if err != nil {
		return nil, fmt.Errorf("the tasks: %w", err)
	}
	dirs := []string{dir}
	if f.extra != "" {
		dirs = append(dirs, f.extra)
	}
	return task.LoadAll(dirs...)
}
