package duel

// A ray counts only if a friendly disc closes the run before the edge.
func (p *Position) flips(to int, out *[64]int) int {
	if p.Board[to] != 0 {
		return 0
	}
	n := 0
	for _, d := range [][2]int{{-1, -1}, {0, -1}, {1, -1}, {-1, 0}, {1, 0}, {-1, 1}, {0, 1}, {1, 1}} {
		start := n
		x, y := to%8+d[0], to/8+d[1]
		for x >= 0 && x < 8 && y >= 0 && y < 8 && p.Board[8*y+x] == -p.Side {
			out[n] = 8*y + x
			n++
			x += d[0]
			y += d[1]
		}
		if x < 0 || x >= 8 || y < 0 || y >= 8 || p.Board[8*y+x] != p.Side {
			n = start
		}
	}
	return n
}

func (p *Position) placements() []Move {
	var buf [64]int
	var moves []Move
	for i := range p.Board {
		if p.flips(i, &buf) > 0 {
			moves = append(moves, Move{-1, i})
		}
	}
	return moves
}

func (p *Position) place(to int) {
	var buf [64]int
	n := p.flips(to, &buf)
	p.Last.Flips = buf[:n]
	p.Board[to] = p.Side
	for _, i := range p.Last.Flips {
		p.Board[i] = p.Side
	}
	p.Side = -p.Side
	if len(p.placements()) != 0 {
		return
	}
	p.Side = -p.Side
	if len(p.placements()) != 0 {
		p.Last.Passed = true
		return
	}
	p.End = "disc_count"
	total := 0
	for _, c := range p.Board {
		total += c
	}
	if total > 0 {
		p.Winner = 1
	} else if total < 0 {
		p.Winner = -1
	}
}
