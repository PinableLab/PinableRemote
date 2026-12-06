package rfb

import (
	"container/list"
	"image"
)

// Retain the shapes used most recently by a session. An unknown ID already
// leaves the displayed cursor unchanged until the next store or known select.
const maxARDCachedCursors = 256
const maxARDCachedCursorBytes = 16 << 20

type ardCursorCacheEntry struct {
	id     uint32
	cursor ardCursor
}

type ardCursorCache struct {
	mru   list.List
	byID  map[uint32]*list.Element
	bytes int
}

func (c *ardCursorCache) get(id uint32) (ardCursor, bool) {
	el, ok := c.byID[id]
	if !ok {
		return ardCursor{}, false
	}
	c.mru.MoveToFront(el)
	return el.Value.(ardCursorCacheEntry).cursor, true
}

func (c *ardCursorCache) put(id uint32, cursor ardCursor) {
	if previous, ok := c.byID[id]; ok {
		c.remove(previous)
	}
	cost := len(cursor.img.Pix)
	if cost > maxARDCachedCursorBytes {
		return
	}
	if c.byID == nil {
		c.byID = make(map[uint32]*list.Element)
	}
	for len(c.byID) >= maxARDCachedCursors || c.bytes+cost > maxARDCachedCursorBytes {
		c.remove(c.mru.Back())
	}
	c.byID[id] = c.mru.PushFront(ardCursorCacheEntry{id: id, cursor: cursor})
	c.bytes += cost
}

func (c *ardCursorCache) remove(el *list.Element) {
	entry := el.Value.(ardCursorCacheEntry)
	c.bytes -= len(entry.cursor.img.Pix)
	delete(c.byID, entry.id)
	c.mru.Remove(el)
}

// ardCursor is a cached shape and its hotspot.
type ardCursor struct {
	img *image.RGBA
	hot image.Point
}
