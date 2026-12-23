package main

import (
	"context"
	"errors"
	"os"

	"github.com/jinhuang712/gotato/eval/adapter"
)

// buildSide builds the gotato of a side into a folder of its own: the change
// from the working tree, and the base from a checkout of the fork, removed
// once built.
func (p *changePlan) buildSide(ctx context.Context, side string) (string, error) {
	dir := p.repo.path(resultsDir, p.stamp+"-"+side+"-bin")
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", err
	}
	if side == headSide {
		return adapter.BuildGotato(ctx, p.repo.path(harnessDir), dir)
	}
	src := repo(repo(dir).path("src"))
	if _, err := git(ctx, p.repo, "worktree", "add", "--detach", string(src), p.fork); err != nil {
		return "", err
	}
	bin, err := adapter.BuildGotato(ctx, src.path(harnessDir), dir)
	// [DATA-LOSS] an interrupt still removes the checkout, or Git keeps a worktree that nobody owns.
	if _, rmErr := git(context.WithoutCancel(ctx), p.repo, "worktree", "remove", "--force", string(src)); rmErr != nil {
		return "", errors.Join(err, rmErr)
	}
	return bin, err
}
