package camera

import (
	"context"

	"github.com/google/uuid"
)

// ListFilter holds query parameters for listing cameras.
type ListFilter struct {
	SiteID   *uuid.UUID
	GroupID  *uuid.UUID
	Status   *Status
	Tags     map[string]string
	Search   string // free-text search on name, IP, serial
	Page     int
	PageSize int
}

// ListResult is a paginated camera list response.
type ListResult struct {
	Cameras    []*Camera `json:"cameras"`
	TotalCount int64     `json:"total_count"`
	Page       int       `json:"page"`
	PageSize   int       `json:"page_size"`
}

// Repository defines persistence operations for cameras.
type Repository interface {
	Create(ctx context.Context, cam *Camera) error
	ByID(ctx context.Context, id uuid.UUID) (*Camera, error)
	ByIP(ctx context.Context, siteID uuid.UUID, ip string) (*Camera, error)
	ByMAC(ctx context.Context, mac string) (*Camera, error)
	List(ctx context.Context, filter ListFilter) (*ListResult, error)
	Update(ctx context.Context, cam *Camera) error
	UpdateStatus(ctx context.Context, id uuid.UUID, status Status) error
	Delete(ctx context.Context, id uuid.UUID) error
	CountBySite(ctx context.Context, siteID uuid.UUID) (int64, error)
	ListBySite(ctx context.Context, siteID uuid.UUID) ([]*Camera, error)
}
