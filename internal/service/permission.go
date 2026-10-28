package service

import (
	"fmt"

	"apartbot/internal/domain"
)

type PermissionGuard struct {
	displayed *domain.ApartmentFilter
	revision  uint64
	approved  bool
}

func (g *PermissionGuard) Invalidate() {
	g.displayed = nil
	g.revision = 0
	g.approved = false
}

func (g *PermissionGuard) Record(f domain.ApartmentFilter, revision uint64) error {
	g.Invalidate()
	if err := f.Validate(); err != nil {
		return err
	}

	copy := f.Clone()
	g.displayed = &copy
	g.revision = revision

	return nil
}

func (g *PermissionGuard) Confirm(approved bool) error {
	if g.displayed == nil {
		return fmt.Errorf("display the filter summary before confirmation")
	}

	if !approved {
		g.Invalidate()
	} else {
		g.approved = true
	}

	return nil
}

func (g *PermissionGuard) Require(f domain.ApartmentFilter, revision uint64) error {
	if !g.approved {
		return fmt.Errorf("user permission is required before activation")
	}

	approved := g.approved && g.displayed != nil && revision == g.revision && f.Equal(*g.displayed)
	g.Invalidate()

	if err := f.Validate(); err != nil {
		return err
	}

	if !approved {
		return fmt.Errorf("user permission is required for the current filter")
	}

	return nil
}
