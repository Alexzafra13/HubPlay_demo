package admin

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"

	"hubplay/internal/api/handlers"
	librarymodel "hubplay/internal/library/model"
)

// AdminStorageHandler cuenta lo que ocupa cada biblioteca y cómo están los
// discos donde viven. Va aparte de /stats porque solo cambia al escanear.
type AdminStorageHandler struct {
	libraries StorageLibraryService
	items     StorageItemReader
	logger    *slog.Logger
}

type StorageLibraryService interface {
	List(ctx context.Context) ([]*librarymodel.Library, error)
}

type StorageItemReader interface {
	SumItemSizesByLibrary(ctx context.Context) (map[string]librarymodel.LibrarySizeRow, error)
}

func NewAdminStorageHandler(libraries StorageLibraryService, items StorageItemReader, logger *slog.Logger) *AdminStorageHandler {
	return &AdminStorageHandler{libraries: libraries, items: items, logger: logger.With("module", "admin-storage")}
}

type diskWire struct {
	Mount       string            `json:"mount"`
	Filesystem  string            `json:"filesystem,omitempty"`
	TotalBytes  uint64            `json:"total_bytes"`
	UsedBytes   uint64            `json:"used_bytes"`
	FreeBytes   uint64            `json:"free_bytes"`
	UsedPercent float64           `json:"used_percent"`
	Libraries   []libraryDiskWire `json:"libraries"`
}

type libraryDiskWire struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	FileCount   int64  `json:"file_count"`
}

// Disks devuelve los discos con bibliotecas, el más ocupado primero. El peso
// sale de la base de datos (el escáner ya lo apuntó): no se recorre nada.
func (h *AdminStorageHandler) Disks(w http.ResponseWriter, r *http.Request) {
	libs, err := h.libraries.List(r.Context())
	if err != nil {
		h.logger.Error("list libraries", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL", "failed to list libraries")
		return
	}
	sizes, err := h.items.SumItemSizesByLibrary(r.Context())
	if err != nil {
		h.logger.Error("sum item sizes", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL", "failed to compute library sizes")
		return
	}

	// Todos los montajes, no solo los físicos: las bibliotecas en un NAS (NFS,
	// SMB) se quedaban fuera.
	mounts, err := disk.Partitions(true)
	if err != nil {
		h.logger.Warn("list mounts", "error", err)
	}
	byMount := map[string]*diskWire{}
	for _, lib := range libs {
		for _, path := range lib.Paths {
			mount, fs := mountFor(path, mounts)
			if mount == "" {
				continue
			}
			d := byMount[mount]
			if d == nil {
				d = &diskWire{Mount: mount, Filesystem: fs}
				byMount[mount] = d
			}
			d.Libraries = append(d.Libraries, libraryDiskWire{
				ID: lib.ID, Name: lib.Name, ContentType: lib.ContentType, Path: path,
				SizeBytes: sizes[lib.ID].TotalBytes, FileCount: sizes[lib.ID].FileCount,
			})
		}
	}

	disks := make([]diskWire, 0, len(byMount))
	for mount, d := range byMount {
		usage, err := disk.Usage(mount)
		if err != nil {
			h.logger.Warn("disk usage", "mount", mount, "error", err)
			continue
		}
		d.TotalBytes, d.UsedBytes, d.FreeBytes, d.UsedPercent = usage.Total, usage.Used, usage.Free, usage.UsedPercent
		slices.SortFunc(d.Libraries, func(a, b libraryDiskWire) int { return cmp.Compare(b.SizeBytes, a.SizeBytes) })
		disks = append(disks, *d)
	}
	slices.SortFunc(disks, func(a, b diskWire) int { return cmp.Compare(b.UsedBytes, a.UsedBytes) })

	handlers.RespondData(w, http.StatusOK, map[string]any{"disks": disks})
}

// mountFor da el montaje de una carpeta: el más largo que la contiene. En
// Windows es la unidad (o el recurso de red, que no sale en la lista).
func mountFor(path string, mounts []disk.PartitionStat) (mount, fs string) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", ""
	}
	if vol := filepath.VolumeName(path); vol != "" {
		return strings.ToUpper(vol) + string(filepath.Separator), ""
	}
	for _, m := range mounts {
		inside := path == m.Mountpoint || strings.HasPrefix(path, strings.TrimSuffix(m.Mountpoint, "/")+"/")
		if inside && len(m.Mountpoint) > len(mount) {
			mount, fs = m.Mountpoint, m.Fstype
		}
	}
	return mount, fs
}
