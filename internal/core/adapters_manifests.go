package core

import (
	"context"

	"github.com/mrz1836/nilbox/internal/launchdefaults"
	"github.com/mrz1836/nilbox/internal/repo"
)

// depsBases reads the base branch each repository's launch defaults set, for the Deps
// page, in one read of the launch defaults per read of the clones. It implements
// manifests.BaseBranches.
type depsBases struct {
	store *launchdefaults.Store
}

// BaseBranches returns each repository's base branch by its name folded, as its own
// launch defaults set it (launchdefaults.Index.BaseBranch); an org's defaults set none.
func (b depsBases) BaseBranches(ctx context.Context) (map[string]string, error) {
	all, err := b.store.All(ctx)
	if err != nil {
		return nil, err
	}

	idx := launchdefaults.NewIndex(all)
	out := map[string]string{}

	for _, d := range all {
		name := repo.Name{Owner: d.Owner, Repo: d.Name}
		if base := idx.BaseBranch(name); d.Name != "" && base != "" {
			out[name.Key()] = base
		}
	}

	return out, nil
}
