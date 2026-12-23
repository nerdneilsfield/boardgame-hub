package duel

func water(i int) bool { return i/7 >= 3 && i/7 <= 5 && i%7 != 0 && i%7 != 3 && i%7 != 6 }
func den(side int) int {
	if side == 1 {
		return 59
	}
	return 3
}
func trap(i, side int) bool { d := den(side); return i == d-1 || i == d+1 || i == d-7*side }
func (p *Position) canTake(from, to, rank int) bool {
	enemy := -p.Side * p.Board[to]
	if enemy == 0 {
		return true
	}
	if enemy < 0 || water(from) != water(to) {
		return false
	}
	if trap(to, p.Side) {
		return true
	}
	if rank == 1 && enemy == 8 {
		return true
	}
	return rank >= enemy && (rank != 8 || enemy != 1)
}

func (p *Position) steps() []Move {
	var moves []Move
	for from, c := range p.Board[:63] {
		rank := c * p.Side
		if rank <= 0 {
			continue
		}
		for _, d := range []int{-7, 7, -1, 1} {
			to := from + d
			if to < 0 || to >= 63 || d == -1 && from%7 == 0 || d == 1 && from%7 == 6 {
				continue
			}
			if water(to) && rank != 1 {
				if rank != 6 && rank != 7 {
					continue
				}
				for water(to) && p.Board[to] == 0 {
					to += d
				}
				if water(to) {
					continue
				}
			}
			if to != den(p.Side) && p.canTake(from, to, rank) {
				moves = append(moves, Move{from, to})
			}
		}
	}
	return moves
}

func (p *Position) step(m Move) {
	p.Last.Captured = p.Board[m.To]
	p.Board[m.To], p.Board[m.From] = p.Board[m.From], 0
	p.Quiet++
	if p.Last.Captured != 0 {
		p.Quiet = 0
	}
	p.Side = -p.Side
	switch {
	case m.To == den(p.Side):
		p.End, p.Winner = "den_taken", -p.Side
	case len(p.steps()) == 0:
		p.End, p.Winner = "no_moves", -p.Side
	case p.Quiet >= 100:
		p.End = "quiet_draw"
	}
}
