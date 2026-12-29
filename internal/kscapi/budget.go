package kscapi

// Budget is an operation-local RPC and response-byte budget. It is not safe
// for concurrent use; one operation owns it while the transport serializes
// calls for its client.
type Budget struct {
	MaxRPCs         int
	MaxBytes        int64
	ReserveRPCs     int
	ReserveBytes    int64
	UsedRPCs        int
	UsedBytes       int64
	reserveRPCs     int
	reserveBytes    int64
	reauthenticated bool
}

// CanAcquire requires an ordinary RPC and enough cleanup budget for a
// Release or EndSession with even the shortest successful reply ({}).
func (b *Budget) CanAcquire() bool {
	return b.valid() && b.reserveRPCs < b.ReserveRPCs && b.ReserveBytes-b.reserveBytes >= 2 &&
		b.UsedRPCs-b.reserveRPCs < b.MaxRPCs-b.ReserveRPCs &&
		b.UsedBytes-b.reserveBytes < b.MaxBytes-b.ReserveBytes
}

// RemainingOrdinaryRPCs returns the number of ordinary (non-reserve) RPCs left
// in the budget, or 0 if the budget is invalid or exhausted.
func (b *Budget) RemainingOrdinaryRPCs() int {
	if !b.valid() {
		return 0
	}
	remaining := (b.MaxRPCs - b.ReserveRPCs) - (b.UsedRPCs - b.reserveRPCs)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// ReserveForChunkedReads ensures enough cleanup reserve slots, reserve bytes,
// and ordinary RPCs remain for chunks of FindHosts, GetItemsChunk, and Release
// (3 RPCs and at least 2 reserve bytes per chunk). It leaves b unchanged and
// returns false if the budget cannot accommodate every chunk.
func (b *Budget) ReserveForChunkedReads(chunks int) bool {
	if !b.valid() || chunks <= 0 || chunks > (b.MaxRPCs-b.reserveRPCs)/3 {
		return false
	}
	neededReserve := max(b.reserveRPCs+chunks, b.ReserveRPCs)
	if neededReserve > b.MaxRPCs || b.ReserveBytes-b.reserveBytes < int64(2*chunks) {
		return false
	}
	if (b.MaxRPCs-neededReserve)-(b.UsedRPCs-b.reserveRPCs) < 2*chunks {
		return false
	}
	b.ReserveRPCs = neededReserve
	return true
}

func (b *Budget) valid() bool {
	return b != nil && b.MaxRPCs > 0 && b.MaxBytes > 0 && b.ReserveRPCs >= 0 && b.ReserveBytes >= 0 &&
		b.ReserveRPCs <= b.MaxRPCs && b.ReserveBytes <= b.MaxBytes && b.UsedRPCs >= 0 && b.UsedBytes >= 0 &&
		b.UsedRPCs <= b.MaxRPCs && b.UsedBytes <= b.MaxBytes && b.reserveRPCs >= 0 && b.reserveRPCs <= b.UsedRPCs &&
		b.reserveRPCs <= b.ReserveRPCs && b.reserveBytes >= 0 && b.reserveBytes <= b.UsedBytes && b.reserveBytes <= b.ReserveBytes
}

func (b *Budget) acquireRPC(reserve bool) error {
	if !b.valid() {
		return ErrInvalidBudget
	}
	remaining, err := b.remainingBytes(reserve)
	if err != nil || remaining == 0 {
		return ErrBudgetExceeded
	}
	limit := b.MaxRPCs - b.ReserveRPCs + b.reserveRPCs
	if reserve {
		limit = b.MaxRPCs
	}
	if b.UsedRPCs >= limit {
		return ErrBudgetExceeded
	}
	b.UsedRPCs++
	if reserve {
		if b.reserveRPCs >= b.ReserveRPCs {
			b.UsedRPCs--
			return ErrBudgetExceeded
		}
		b.reserveRPCs++
	}
	return nil
}

func (b *Budget) remainingBytes(reserve bool) (int64, error) {
	if !b.valid() {
		return 0, ErrInvalidBudget
	}
	ordinaryBytes := b.UsedBytes - b.reserveBytes
	limit := b.MaxBytes - b.ReserveBytes - ordinaryBytes
	if reserve {
		limit = b.ReserveBytes - b.reserveBytes
		if total := b.MaxBytes - b.UsedBytes; total < limit {
			limit = total
		}
	}
	if limit < 0 {
		return 0, ErrBudgetExceeded
	}
	return limit, nil
}

func (b *Budget) consumeBytes(n int64, reserve bool) error {
	remaining, err := b.remainingBytes(reserve)
	if err != nil {
		return err
	}
	if n < 0 || n > remaining {
		return ErrBudgetExceeded
	}
	b.UsedBytes += n
	if reserve {
		b.reserveBytes += n
	}
	return nil
}
