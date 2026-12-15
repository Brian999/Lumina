package library

import (
	"path/filepath"
	"time"

	"prismplayer/internal/photo"
)

// NewPhotoItem builds a detached photo item for files opened outside the library.
func NewPhotoItem(id, path string, size, mtime int64) *Item {
	return photoItem(id, nil, path, size, mtime)
}

// photoItem builds an index entry for an image. Read-only EXIF fields are
// refreshed from the file; user-edited fields and manual titles are preserved.
func photoItem(id string, old *Item, path string, size, mtime int64) *Item {
	m := photo.ReadMeta(path)
	it := &Item{
		ID:      id,
		Path:    path,
		Kind:    "photo",
		Size:    size,
		ModTime: mtime,
		AddedAt: time.Now().UnixMilli(),
		Width:   m.Width,
		Height:  m.Height,
	}
	pm := &PhotoMeta{
		Format:      m.Format,
		Width:       m.Width,
		Height:      m.Height,
		Camera:      m.Camera,
		Lens:        m.Lens,
		DateTaken:   m.DateTaken,
		Exposure:    m.Exposure,
		Aperture:    m.Aperture,
		ISO:         m.ISO,
		FocalLength: m.FocalLength,
		GPSLat:      m.GPSLat,
		GPSLon:      m.GPSLon,
		Orientation: m.Orientation,
		Description: m.Description,
		Artist:      m.Artist,
		Copyright:   m.Copyright,
		Keywords:    m.Keywords,
	}
	if old != nil {
		it.AddedAt = old.AddedAt
		it.PlayCount = old.PlayCount
		it.LastPlayed = old.LastPlayed
		it.Missing = false
		if old.Title != "" {
			it.Title = old.Title
		}
		if old.Photo != nil {
			if old.Photo.Description != "" {
				pm.Description = old.Photo.Description
			}
			if old.Photo.Artist != "" {
				pm.Artist = old.Photo.Artist
			}
			if old.Photo.Copyright != "" {
				pm.Copyright = old.Photo.Copyright
			}
			if old.Photo.Keywords != "" {
				pm.Keywords = old.Photo.Keywords
			}
			if old.Photo.Rating != 0 {
				pm.Rating = old.Photo.Rating
			}
		}
	}
	if it.Title == "" {
		it.Title = cleanTitle(filepath.Base(path))
	}
	it.Artist = pm.Artist
	if it.Artist == "" {
		it.Artist = "Unknown Artist"
	}
	it.Photo = pm
	return it
}
