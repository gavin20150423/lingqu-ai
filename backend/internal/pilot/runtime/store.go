package runtime

type Store interface {
	AcquireLease(accountID, requestID string, maxConcurrency int, ttlMS int64, metadata LeaseMetadata) LeaseResult
	// ReleaseLease returns Found for a live lease or retained audit tombstone;
	// callers must check Active before applying success/failure side effects.
	ReleaseLease(leaseID string) LeaseReleaseResult
	Inflight(accountID string) int
	SetSticky(key, accountID string, ttlMS int64)
	GetSticky(key string) (StickyState, bool)
}
