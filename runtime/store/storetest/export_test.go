package storetest

import (
	"context"
	"fmt"
)

// The Check functions run a suite without a testing.T and return the problems
// it found, named by check, so a test can prove the suite catches a broken
// store.

// CheckRecords is the checks of store.Records.
func CheckRecords(ctx context.Context, backing Backing) []error {
	return problemsOf(ctx, backing, recordsChecks)
}

// CheckLister is CheckRecords for the checks of store.Lister.
func CheckLister(ctx context.Context, backing Backing) []error {
	return problemsOf(ctx, backing, listerChecks)
}

// CheckLiveness is CheckRecords for the checks of store.Liveness.
func CheckLiveness(ctx context.Context, backing LivenessBacking, options ...LivenessOption) []error {
	return problemsOf(ctx, withClock(backing, options), livenessChecks)
}

// CheckDefinitions is CheckRecords for the checks of store.Definitions.
func CheckDefinitions(ctx context.Context, backing DefinitionsBacking) []error {
	return problemsOf(ctx, backing, definitionsChecks)
}

func problemsOf[S any](ctx context.Context, backing func() (S, func(), error), checks []check[S]) []error {
	var problems []error
	for _, c := range checks {
		if err := runCheck(ctx, backing, c); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", c.name, err))
		}
	}
	return problems
}
