package adapters

import (
	"fmt"
	"slices"
	"strings"
)

type Registry struct {
	order []string
	byID  map[string]ServiceAdapter
}

func NewRegistry(list ...ServiceAdapter) *Registry {
	r := &Registry{byID: make(map[string]ServiceAdapter, len(list))}
	for _, a := range list {
		id := a.ServiceID()
		if _, ok := r.byID[id]; ok {
			panic(fmt.Sprintf("adapters: duplicate adapter id %q", id))
		}
		r.order = append(r.order, id)
		r.byID[id] = a
	}
	return r
}

func (r *Registry) Get(id string) (ServiceAdapter, bool) {
	a, ok := r.byID[id]
	return a, ok
}

func (r *Registry) IDs() []string {
	return slices.Clone(r.order)
}

func (r *Registry) Len() int {
	return len(r.order)
}

func (r *Registry) Fingerprint() string {
	return strings.Join(slices.Sorted(slices.Values(r.order)), "+")
}
