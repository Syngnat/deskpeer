package main

import (
	"github.com/egoist/mygo/ui"
)

// qrMatrix builds a minimal scannable ISO-18004 Version 2 or Version 3 (ECC Level L/M) byte-mode QR code matrix.
// Supports arbitrary short payloads such as deskpeer://qr-approve?id=... up to 53 bytes cleanly without external deps.
type qrMatrix struct {
	Size int
	Dark []bool
}

func (q qrMatrix) At(row, col int) bool {
	if row < 0 || col < 0 || row >= q.Size || col >= q.Size {
		return false
	}
	return q.Dark[row*q.Size+col]
}

// encodeQRMatrix encodes text into an ISO/IEC 18004 ECC-L byte-mode QR matrix (Version 3..5, up to 106 bytes).
func encodeQRMatrix(text string) qrMatrix {
	raw := []byte(text)
	// Single-block ECC-L tables:
	// V3-L: 29x29, 55 data, 15 EC (max 53 payload bytes), align at (22)
	// V4-L: 33x33, 80 data, 20 EC (max 78 payload bytes), align at (26)
	// V5-L: 37x37, 108 data, 26 EC (max 106 payload bytes), align at (30)
	ver := 3
	size := 29
	dataCap := 55
	ecCount := 15
	alignPos := 22
	switch {
	case len(raw) > 106:
		// Refuse to emit a silently truncated QR payload.
		return qrMatrix{}
	case len(raw) > 78:
		ver = 5
		size = 37
		dataCap = 108
		ecCount = 26
		alignPos = 30
	case len(raw) > 53:
		ver = 4
		size = 33
		dataCap = 80
		ecCount = 20
		alignPos = 26
	}
	_ = ver

	// Build bit stream: Byte mode (0100), 8-bit length, payload, terminator 0000, pad bytes 0xEC/0x11.
	bits := make([]byte, 0, dataCap*8)
	appendBits := func(val, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	appendBits(0b0100, 4)
	appendBits(len(raw), 8)
	for _, b := range raw {
		appendBits(int(b), 8)
	}
	appendBits(0, 4)
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	codewords := make([]byte, dataCap)
	for i := 0; i < len(bits)/8 && i < dataCap; i++ {
		var b byte
		for bit := range 8 {
			b = (b << 1) | bits[i*8+bit]
		}
		codewords[i] = b
	}
	padBytes := [2]byte{0xEC, 0x11}
	for i, pIdx := len(bits)/8, 0; i < dataCap; i, pIdx = i+1, (pIdx+1)%2 {
		codewords[i] = padBytes[pIdx]
	}

	ec := qrReedSolomon(codewords, ecCount)
	allCodewords := append(codewords, ec...)

	modules := make([]int8, size*size) // 0=unset, 1=dark(func), -1=light(func)
	setFunc := func(r, c int, dark bool) {
		if r < 0 || c < 0 || r >= size || c >= size {
			return
		}
		if dark {
			modules[r*size+c] = 1
		} else {
			modules[r*size+c] = -1
		}
	}
	drawFinder := func(r0, c0 int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := r0+dr, c0+dc
				if r < 0 || c < 0 || r >= size || c >= size {
					continue
				}
				if dr == -1 || dr == 7 || dc == -1 || dc == 7 {
					setFunc(r, c, false)
					continue
				}
				outer := dr == 0 || dr == 6 || dc == 0 || dc == 6
				inner := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
				setFunc(r, c, outer || inner)
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(0, size-7)
	drawFinder(size-7, 0)

	// Alignment pattern at alignPos for v3..v5
	for dr := -2; dr <= 2; dr++ {
		for dc := -2; dc <= 2; dc++ {
			dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
			setFunc(alignPos+dr, alignPos+dc, dark)
		}
	}
	// Timing patterns & dark module
	for i := 8; i < size-8; i++ {
		dark := i%2 == 0
		if modules[6*size+i] == 0 {
			setFunc(6, i, dark)
		}
		if modules[i*size+6] == 0 {
			setFunc(i, 6, dark)
		}
	}
	setFunc(size-8, 8, true)

	// Reserve format info areas before placing data bits
	for i := 0; i <= 8; i++ {
		if modules[8*size+i] == 0 {
			setFunc(8, i, false)
		}
		if modules[i*size+8] == 0 {
			setFunc(i, 8, false)
		}
	}
	for i := size - 8; i < size; i++ {
		if modules[8*size+i] == 0 {
			setFunc(8, i, false)
		}
		if modules[i*size+8] == 0 {
			setFunc(i, 8, false)
		}
	}

	// Place data + EC bits in standard zig-zag with Mask 0: (r+c)%2 == 0
	bitIdx := 0
	totalBits := len(allCodewords) * 8
	darkOut := make([]bool, size*size)
	for i, v := range modules {
		if v == 1 {
			darkOut[i] = true
		}
	}
	up := true
	for col := size - 1; col > 0; col -= 2 {
		if col == 6 {
			col--
		}
		for step := 0; step < size; step++ {
			r := step
			if up {
				r = size - 1 - step
			}
			for dc := 0; dc < 2; dc++ {
				c := col - dc
				if modules[r*size+c] != 0 {
					continue
				}
				var bit bool
				if bitIdx < totalBits {
					bit = ((allCodewords[bitIdx/8] >> (7 - (bitIdx % 8))) & 1) == 1
					bitIdx++
				}
				if (r+c)%2 == 0 {
					bit = !bit
				}
				darkOut[r*size+c] = bit
			}
		}
		up = !up
	}

	// Format Info for ECC Level L (01) + Mask 0 (000) -> 15-bit BCH + mask 0x5412 = 0x77C4 (111011111000100)
	const formatLMask0 = 0b111011111000100
	formatCoords1 := [15][2]int{
		{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8},
		{7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8},
	}
	for i := range 15 {
		bit := ((formatLMask0 >> (14 - i)) & 1) == 1
		rc := formatCoords1[i]
		darkOut[rc[0]*size+rc[1]] = bit
		if i < 7 {
			darkOut[(size-1-i)*size+8] = bit
		} else {
			darkOut[8*size+(size-15+i)] = bit
		}
	}
	darkOut[(size-8)*size+8] = true

	return qrMatrix{Size: size, Dark: darkOut}
}

func qrReedSolomon(data []byte, ecLen int) []byte {
	gfExp := make([]byte, 512)
	gfLog := make([]byte, 256)
	x := 1
	for i := range 255 {
		gfExp[i] = byte(x)
		gfLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11d
		}
	}
	for i := 255; i < 512; i++ {
		gfExp[i] = gfExp[i-255]
	}
	gfMul := func(a, b byte) byte {
		if a == 0 || b == 0 {
			return 0
		}
		return gfExp[int(gfLog[a])+int(gfLog[b])]
	}

	gen := []byte{1}
	for i := range ecLen {
		next := make([]byte, len(gen)+1)
		root := gfExp[i]
		for j, g := range gen {
			next[j] ^= g
			next[j+1] ^= gfMul(g, root)
		}
		gen = next
	}

	rem := make([]byte, len(data)+ecLen)
	copy(rem, data)
	for i := range len(data) {
		factor := rem[i]
		if factor == 0 {
			continue
		}
		for j := range len(gen) {
			rem[i+j] ^= gfMul(gen[j], factor)
		}
	}
	return rem[len(data):]
}

func (m qrMatrix) BoolGrid() [][]bool {
	if m.Size <= 0 {
		return nil
	}
	grid := make([][]bool, m.Size)
	for r := 0; r < m.Size; r++ {
		row := make([]bool, m.Size)
		for col := 0; col < m.Size; col++ {
			row[col] = m.At(r, col)
		}
		grid[r] = row
	}
	return grid
}

// qrMatrixWidget renders a pre-encoded QR matrix with a full ISO/IEC 18004 4-module quiet zone.
func qrMatrixWidget(c *ui.Context, p palette, matrix [][]bool, boxSize float32) {
	ui.Column(c).
		Width(boxSize).
		Height(boxSize).
		Radius(8).
		Background(ui.Hex("#FFFFFF")).
		Border(1, p.AccentSoftBorder).
		Padding(2).
		Center().
		Children(func() {
			ui.Box(c).Fill().Draw(func(painter *ui.Painter, rect ui.Rect) {
				n := len(matrix)
				if n == 0 {
					return
				}
				const quietModules = 4
				totalModules := float32(n + quietModules*2)
				cell := min(rect.W, rect.H) / totalModules
				ox := rect.X + (rect.W-cell*float32(n))*0.5
				oy := rect.Y + (rect.H-cell*float32(n))*0.5
				fg := ui.Hex("#141117")
				for r, row := range matrix {
					for col, dark := range row {
						if dark {
							painter.Fill(ui.Rect{
								X: ox + float32(col)*cell,
								Y: oy + float32(r)*cell,
								W: cell + 0.15,
								H: cell + 0.15,
							}, fg, 0)
						}
					}
				}
			})
		})
}

// qrCodeWidget renders a crisp vector QR matrix with a full ISO/IEC 18004 4-module quiet zone.
func qrCodeWidget(c *ui.Context, p palette, payload string, boxSize float32) {
	qrMatrixWidget(c, p, encodeQRMatrix(payload).BoolGrid(), boxSize)
}
