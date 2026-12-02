package cmd

import (
	"context"
	"strings"

	"github.com/sebrandon1/rosetta/project"
)

// labelResolver stands in for the O2IMS inventory: it accepts every series
// and derives the resource ID from its identity labels (class/cluster/node).
// It is the default for offline use; eval --o2ims-url uses the real
// inventory resolver (rosetta/inventory) instead.
type labelResolver struct{}

func (labelResolver) Resolve(_ context.Context, class string, id map[string]string) (project.Resource, bool, error) {
	parts := append([]string{class}, project.IdentityPath(id)...)
	return project.Resource{ID: strings.Join(parts, "/"), TypeID: class}, true, nil
}
