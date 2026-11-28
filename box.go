package cenc

import (
	"encoding/binary"
	"fmt"
)

type boxNode struct {
	Type     string
	Start    int64
	End      int64
	Header   int64
	Payload  []byte
	Parent   *boxNode
	Children []*boxNode
}

var containerBoxes = map[string]bool{
	"moov": true, "trak": true, "mdia": true, "minf": true,
	"stbl": true, "mvex": true, "moof": true, "traf": true,
	"sinf": true, "schi": true, "edts": true, "dinf": true,
}

func parseBoxTree(data []byte) (*boxNode, error) {
	root := &boxNode{Type: "", Start: 0, End: int64(len(data))}
	if err := parseBoxRange(data, 0, int64(len(data)), root); err != nil {
		return nil, err
	}
	return root, nil
}

func parseBoxRange(data []byte, start, end int64, parent *boxNode) error {
	for start < end {
		if end-start < 8 {
			return fmt.Errorf("truncated box header at offset %d", start)
		}
		size := int64(binary.BigEndian.Uint32(data[start : start+4]))
		typ := string(data[start+4 : start+8])
		header := int64(8)
		if size == 1 {
			if end-start < 16 {
				return fmt.Errorf("truncated extended box header at offset %d", start)
			}
			size = int64(binary.BigEndian.Uint64(data[start+8 : start+16]))
			header = 16
		} else if size == 0 {
			size = end - start
		}
		if size < header || start+size > end {
			return fmt.Errorf("invalid %q box size %d at offset %d", typ, size, start)
		}
		node := &boxNode{
			Type: typ, Start: start, End: start + size, Header: header,
			Payload: data[start+header : start+size], Parent: parent,
		}
		parent.Children = append(parent.Children, node)
		if containerBoxes[typ] {
			if err := parseBoxRange(data, node.Start+header, node.End, node); err != nil {
				return err
			}
		} else if typ == "stsd" {
			if len(node.Payload) < 8 {
				return fmt.Errorf("truncated stsd at offset %d", node.Start)
			}
			if err := parseBoxRange(data, node.Start+header+8, node.End, node); err != nil {
				return err
			}
		} else if visualSampleEntry(typ) {
			const visualHeaderSize = int64(78)
			if node.Start+header+visualHeaderSize <= node.End {
				if err := parseBoxRange(data, node.Start+header+visualHeaderSize, node.End, node); err != nil {
					return err
				}
			}
		} else if audioSampleEntry(typ) {
			const audioHeaderSize = int64(28)
			if node.Start+header+audioHeaderSize <= node.End {
				if err := parseBoxRange(data, node.Start+header+audioHeaderSize, node.End, node); err != nil {
					return err
				}
			}
		}
		start += size
	}
	return nil
}

func visualSampleEntry(typ string) bool {
	switch typ {
	case "encv", "avc1", "avc3", "hvc1", "hev1", "av01", "vp08", "vp09":
		return true
	default:
		return false
	}
}

func audioSampleEntry(typ string) bool {
	switch typ {
	case "enca", "mp4a", "ac-3", "ec-3", "Opus":
		return true
	default:
		return false
	}
}

func (n *boxNode) child(typ string) *boxNode {
	if n == nil {
		return nil
	}
	for _, child := range n.Children {
		if child.Type == typ {
			return child
		}
	}
	return nil
}

func (n *boxNode) path() []*boxNode {
	var path []*boxNode
	for cur := n; cur != nil; cur = cur.Parent {
		path = append(path, cur)
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

func (n *boxNode) in(typ string) bool {
	for cur := n.Parent; cur != nil; cur = cur.Parent {
		if cur.Type == typ {
			return true
		}
	}
	return false
}

func walkBoxes(n *boxNode, fn func(*boxNode)) {
	for _, child := range n.Children {
		fn(child)
		walkBoxes(child, fn)
	}
}

type cursor struct {
	b   []byte
	off int
	err error
}

func newCursor(b []byte) *cursor { return &cursor{b: b} }

func (c *cursor) remaining() int { return len(c.b) - c.off }

func (c *cursor) need(n int) bool {
	if c.err != nil {
		return false
	}
	if n < 0 || c.off+n > len(c.b) {
		c.err = fmt.Errorf("unexpected end of box data at byte %d", c.off)
		return false
	}
	return true
}

func (c *cursor) skip(n int) {
	if c.need(n) {
		c.off += n
	}
}

func (c *cursor) u8() uint8 {
	if !c.need(1) {
		return 0
	}
	v := c.b[c.off]
	c.off++
	return v
}

func (c *cursor) u16() uint16 {
	if !c.need(2) {
		return 0
	}
	v := binary.BigEndian.Uint16(c.b[c.off : c.off+2])
	c.off += 2
	return v
}

func (c *cursor) u24() uint32 {
	if !c.need(3) {
		return 0
	}
	v := uint32(c.b[c.off])<<16 | uint32(c.b[c.off+1])<<8 | uint32(c.b[c.off+2])
	c.off += 3
	return v
}

func (c *cursor) u32() uint32 {
	if !c.need(4) {
		return 0
	}
	v := binary.BigEndian.Uint32(c.b[c.off : c.off+4])
	c.off += 4
	return v
}

func (c *cursor) i32() int32 {
	return int32(c.u32())
}

func (c *cursor) u64() uint64 {
	if !c.need(8) {
		return 0
	}
	v := binary.BigEndian.Uint64(c.b[c.off : c.off+8])
	c.off += 8
	return v
}

func (c *cursor) bytes(n int) []byte {
	if !c.need(n) {
		return nil
	}
	v := c.b[c.off : c.off+n]
	c.off += n
	return v
}
