package rfb

import (
	"image"
	"testing"
)

func TestARDCursorCacheBoundsAndRefreshesRecentlyUsedEntries(t *testing.T) {
	var c ardCursorCache
	small := ardCursor{img: image.NewRGBA(image.Rect(0, 0, 8, 8)), hot: image.Pt(1, 2)}
	for id := uint32(0); id < maxARDCachedCursors; id++ {
		c.put(id, small)
	}
	if got, ok := c.get(0); !ok || got.hot != small.hot {
		t.Fatal("recently accessed cursor was missing")
	}
	c.put(maxARDCachedCursors, small)
	if _, ok := c.get(1); ok {
		t.Fatal("least recently used cursor was not evicted")
	}
	if _, ok := c.get(0); !ok || len(c.byID) != maxARDCachedCursors {
		t.Fatalf("cache size = %d, or recently used cursor evicted", len(c.byID))
	}

	var largeCache ardCursorCache
	large := ardCursor{img: image.NewRGBA(image.Rect(0, 0, maxCursorSize, maxCursorSize))}
	rooms := maxARDCachedCursorBytes / len(large.img.Pix)
	for id := 0; id <= rooms; id++ {
		largeCache.put(uint32(id), large)
	}
	if _, ok := largeCache.get(0); ok || len(largeCache.byID) != rooms || largeCache.bytes != maxARDCachedCursorBytes {
		t.Fatalf("byte budget: entries = %d, bytes = %d", len(largeCache.byID), largeCache.bytes)
	}
	largeCache.put(uint32(rooms), small)
	if largeCache.bytes != maxARDCachedCursorBytes-len(large.img.Pix)+len(small.img.Pix) {
		t.Fatalf("replacement bytes = %d", largeCache.bytes)
	}
}
