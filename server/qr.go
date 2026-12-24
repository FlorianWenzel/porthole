package main

// QR codes, as much of them as a web address needs: bytes, the lowest level
// of error correction, versions 1 to 6 (up to 134 bytes).

import "errors"

// Data and error-correction bytes per version (1..6) at level L, all in one
// block except version 6, which has two.
var qrSizes = [7]struct{ data, ec, blocks int }{{}, {19, 7, 1}, {34, 10, 1}, {55, 15, 1}, {80, 20, 1}, {108, 26, 1}, {136, 36, 2}}

// gfMul multiplies in the field the codes' arithmetic is done in.
func gfMul(a, b byte) byte {
	var product byte
	for ; b > 0; b >>= 1 {
		if b&1 != 0 {
			product ^= a
		}
		carry := a & 0x80
		a <<= 1
		if carry != 0 {
			a ^= 0x1d
		}
	}
	return product
}

// reedSolomon gives the error-correction bytes for a block.
func reedSolomon(data []byte, count int) []byte {
	// the generator polynomial: (x - 2^0)(x - 2^1)...
	generator := make([]byte, count)
	generator[count-1] = 1
	root := byte(1)
	for i := 0; i < count; i++ {
		for j := 0; j < count; j++ {
			generator[j] = gfMul(generator[j], root)
			if j+1 < count {
				generator[j] ^= generator[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	rest := make([]byte, count)
	for _, b := range data {
		factor := b ^ rest[0]
		copy(rest, rest[1:])
		rest[count-1] = 0
		for i := range rest {
			rest[i] ^= gfMul(generator[i], factor)
		}
	}
	return rest
}

// QRCode gives the code for a text as a square of modules, true for dark.
func QRCode(text string) ([][]bool, error) {
	version := 0
	for v := 1; v <= 6; v++ {
		if len(text)+2 <= qrSizes[v].data {
			version = v
			break
		}
	}
	if version == 0 {
		return nil, errors.New("too long for a QR code here")
	}
	spec := qrSizes[version]
	total := spec.data
	// The bits: "bytes follow", how many, the bytes, an end, and padding.
	var bits []bool
	push := func(value, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, value>>i&1 == 1)
		}
	}
	push(4, 4)
	push(len(text), 8)
	for i := 0; i < len(text); i++ {
		push(int(text[i]), 8)
	}
	push(0, min(4, total*8-len(bits)))
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	for pad := 0; len(bits) < total*8; pad++ {
		push([2]int{0xec, 0x11}[pad%2], 8)
	}
	data := make([]byte, total)
	for i, bit := range bits {
		if bit {
			data[i/8] |= 0x80 >> (i % 8)
		}
	}
	// Blocks, each with its error correction, interleaved.
	perBlock := total / spec.blocks
	ecEach := spec.ec / spec.blocks
	var blocks, corrections [][]byte
	for b := 0; b < spec.blocks; b++ {
		block := data[b*perBlock : (b+1)*perBlock]
		blocks = append(blocks, block)
		corrections = append(corrections, reedSolomon(block, ecEach))
	}
	var stream []byte
	for i := 0; i < perBlock; i++ {
		for _, block := range blocks {
			stream = append(stream, block[i])
		}
	}
	for i := 0; i < ecEach; i++ {
		for _, correction := range corrections {
			stream = append(stream, correction[i])
		}
	}

	size := 17 + 4*version
	dark := make([][]bool, size)
	fixed := make([][]bool, size) // modules that are not data
	for i := range dark {
		dark[i], fixed[i] = make([]bool, size), make([]bool, size)
	}
	set := func(x, y int, on bool) {
		if x >= 0 && y >= 0 && x < size && y < size {
			dark[y][x], fixed[y][x] = on, true
		}
	}
	// The three corner squares with their light surround.
	for _, corner := range [][2]int{{0, 0}, {size - 7, 0}, {0, size - 7}} {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				ring := max(abs(dx-3), abs(dy-3))
				set(corner[0]+dx, corner[1]+dy, ring != 2 && ring <= 3)
			}
		}
	}
	// The small square near the fourth corner (from version 2 on).
	if version >= 2 {
		centre := size - 7
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				set(centre+dx, centre+dy, max(abs(dx), abs(dy)) != 1)
			}
		}
	}
	// The dotted lines between the corner squares, and the lone dark module.
	for i := 8; i < size-8; i++ {
		set(i, 6, i%2 == 0)
		set(6, i, i%2 == 0)
	}
	set(8, size-8, true)
	// Room for the format bits, filled in once the mask is chosen.
	for i := 0; i < 9; i++ {
		if !fixed[8][i] {
			set(i, 8, false)
		}
		if !fixed[i][8] {
			set(8, i, false)
		}
	}
	for i := 0; i < 8; i++ {
		set(size-1-i, 8, false)
		set(8, size-1-i, false)
	}
	// The data, snaking upwards and downwards in columns of two from the
	// bottom right, under mask 0 (every other module turned).
	bit := 0
	upwards := true
	for right := size - 1; right > 0; right -= 2 {
		if right == 6 {
			right--
		}
		for step := 0; step < size; step++ {
			y := step
			if upwards {
				y = size - 1 - step
			}
			for _, x := range []int{right, right - 1} {
				if fixed[y][x] {
					continue
				}
				on := false
				if bit < len(stream)*8 {
					on = stream[bit/8]>>(7-bit%8)&1 == 1
				}
				bit++
				dark[y][x] = on != ((x+y)%2 == 0)
			}
		}
		upwards = !upwards
	}
	// The format: level L and mask 0, with its own error correction.
	format := 0b01000 // level L (01), mask 000
	rest := format << 10
	for i := 14; i >= 10; i-- {
		if rest>>i&1 == 1 {
			rest ^= 0x537 << (i - 10)
		}
	}
	word := (format<<10 | rest) ^ 0x5412
	for i := 0; i < 15; i++ {
		on := word>>i&1 == 1
		// once round the top left corner...
		switch {
		case i < 6:
			dark[i][8] = on
		case i < 8:
			dark[i+1][8] = on
		case i == 8:
			dark[8][7] = on
		default:
			dark[8][14-i] = on
		}
		// ...and once split between the other two.
		if i < 8 {
			dark[8][size-1-i] = on
		} else {
			dark[size-15+i][8] = on
		}
	}
	return dark, nil
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
