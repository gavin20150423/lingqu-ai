package runtime

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestEmbeddedLeaseNamespace(t *testing.T) {
	now := WithNow(func() int64 { return 1000 })
	legacy := NewMemoryStore(now)
	embedded := NewMemoryStore(now, WithEmbeddedLeases())
	old := legacy.AcquireLease("12", "embed_abc", 1, 60_000, LeaseMetadata{})
	local := embedded.AcquireLease("12", "embed_abc", 1, 60_000, LeaseMetadata{})
	if old.LeaseID != "lease_embed_abc_12_1000_1" || IsEmbeddedLease(old.LeaseID) || !IsEmbeddedLease(local.LeaseID) || !IsEmbeddedLease(" "+local.LeaseID+" ") {
		t.Fatal("lease namespaces must be disjoint and preserve legacy IDs")
	}
	if legacy.ReleaseLease(local.LeaseID).Found || embedded.ReleaseLease(old.LeaseID).Found {
		t.Fatal("lease released by unrelated runtime")
	}
	if !legacy.ReleaseLease(old.LeaseID).Active || !embedded.ReleaseLease(local.LeaseID).Active {
		t.Fatal("owner failed to release lease")
	}
}

func TestMemoryStoreEnforcesConcurrencyAndReleases(t *testing.T) {
	store := NewMemoryStore()

	first := store.AcquireLease("acct_1", "req_1", 1, 60_000, LeaseMetadata{})
	second := store.AcquireLease("acct_1", "req_2", 1, 60_000, LeaseMetadata{})

	if !first.Acquired {
		t.Fatalf("first lease was not acquired")
	}
	if second.Acquired {
		t.Fatalf("second lease should not be acquired")
	}
	if got := store.Inflight("acct_1"); got != 1 {
		t.Fatalf("inflight = %d, want 1", got)
	}
	store.ReleaseLease(first.LeaseID)
	third := store.AcquireLease("acct_1", "req_3", 1, 60_000, LeaseMetadata{})
	if !third.Acquired {
		t.Fatalf("third lease should be acquired after release")
	}
}

func TestMemoryStoreReleaseReportsActiveForLiveLease(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))
	lease := store.AcquireLease("acct_live", "req_live", 1, 1000, LeaseMetadata{})
	if !lease.Acquired {
		t.Fatal("lease was not acquired")
	}
	release := store.ReleaseLease(lease.LeaseID)
	if !release.Found || !release.Active {
		t.Fatalf("release = %+v, want found active lease", release)
	}
}

func TestMemoryStoreReturnsSelectionMetadataAfterLeaseTTLExpires(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))
	lease := store.AcquireLease("acct_fallback", "req_fallback", 1, 1000, LeaseMetadata{
		SelectionReason: "last_resort",
	})
	if !lease.Acquired {
		t.Fatal("lease was not acquired")
	}

	now = 2500
	if got := store.Inflight("acct_fallback"); got != 0 {
		t.Fatalf("inflight after lease TTL = %d, want 0", got)
	}
	release := store.ReleaseLease(lease.LeaseID)
	if !release.Found || release.Active || release.Metadata.SelectionReason != "last_resort" {
		t.Fatalf("release metadata = %+v, want inactive retained last_resort reason", release)
	}
	if len(store.leaseMetadataTombstones) != 0 || len(store.leaseMetadataExpiry) != 0 {
		t.Fatalf("consumed tombstone was not removed: records=%d heap=%d", len(store.leaseMetadataTombstones), len(store.leaseMetadataExpiry))
	}
}

func TestMemoryStoreBoundsExpiredLeaseMetadataTombstones(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))
	store.leaseMetadataLimit = 2
	for index := 0; index < 3; index++ {
		lease := store.AcquireLease("acct_"+strconv.Itoa(index), "req_"+strconv.Itoa(index), 1, 1000, LeaseMetadata{
			SelectionReason: "last_resort",
		})
		if !lease.Acquired {
			t.Fatalf("lease %d was not acquired", index)
		}
	}

	now = 2500
	store.Inflight("unused")
	if got := len(store.leaseMetadataTombstones); got != 2 {
		t.Fatalf("metadata tombstones = %d, want bounded size 2", got)
	}
	if got := len(store.leaseMetadataExpiry); got != 2 {
		t.Fatalf("metadata expiry heap = %d, want bounded size 2", got)
	}
}

func TestMemoryStoreStickyTTL(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))

	store.SetSticky("openai:speed:user1", "acct_1", 5000)
	sticky, ok := store.GetSticky("openai:speed:user1")
	if !ok || sticky.AccountID != "acct_1" || sticky.UpdatedAtMS != 1000 {
		t.Fatalf("sticky = %+v ok=%v", sticky, ok)
	}

	now = 7001
	_, ok = store.GetSticky("openai:speed:user1")
	if ok {
		t.Fatalf("sticky should expire")
	}
}

func TestMemoryStoreIncrementallyCleansOneShotStickies(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))
	for index := 0; index < maxStickyCleanupPerOperation+20; index++ {
		store.SetSticky("expired_"+strconv.Itoa(index), "acct_1", 1000)
	}

	now = 3000
	store.SetSticky("current", "acct_2", 1000)
	if got := len(store.stickies); got != 21 {
		t.Fatalf("stickies after bounded cleanup = %d, want 21", got)
	}
	store.SetSticky("current", "acct_2", 1000)
	if got := len(store.stickies); got != 1 {
		t.Fatalf("stickies after follow-up cleanup = %d, want 1", got)
	}
}

func TestMemoryStoreUpdatesStickyExpiryWithoutGrowingHeap(t *testing.T) {
	now := int64(1000)
	store := NewMemoryStore(WithNow(func() int64 { return now }))
	store.SetSticky("session", "acct_1", 1000)
	now = 1500
	store.SetSticky("session", "acct_2", 2000)

	if got := len(store.stickyExpiry); got != 1 {
		t.Fatalf("sticky expiry entries = %d, want 1", got)
	}
	now = 2600
	sticky, ok := store.GetSticky("session")
	if !ok || sticky.AccountID != "acct_2" {
		t.Fatalf("updated sticky = %+v ok=%v", sticky, ok)
	}
}

func TestMemoryStoreConcurrentAcquireNeverExceedsLimit(t *testing.T) {
	store := NewMemoryStore()
	const maxConcurrency = 16
	var acquired atomic.Int64
	var leases sync.Map
	var wg sync.WaitGroup
	for index := 0; index < 200; index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			lease := store.AcquireLease("acct_parallel", "req_"+strconv.Itoa(index), maxConcurrency, 60_000, LeaseMetadata{})
			if lease.Acquired {
				acquired.Add(1)
				leases.Store(lease.LeaseID, struct{}{})
			}
		}(index)
	}
	wg.Wait()
	if acquired.Load() != maxConcurrency {
		t.Fatalf("acquired = %d, want %d", acquired.Load(), maxConcurrency)
	}
	if got := store.Inflight("acct_parallel"); got != maxConcurrency {
		t.Fatalf("inflight = %d, want %d", got, maxConcurrency)
	}
	leases.Range(func(key, _ any) bool {
		id, ok := key.(string)
		if !ok {
			t.Fatalf("unexpected lease key type %T", key)
		}
		store.ReleaseLease(id)
		return true
	})
	if got := store.Inflight("acct_parallel"); got != 0 {
		t.Fatalf("inflight after release = %d", got)
	}
}

func BenchmarkMemoryStoreAcquireReleaseParallel(b *testing.B) {
	store := NewMemoryStore()
	var requestID atomic.Uint64
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			id := requestID.Add(1)
			lease := store.AcquireLease("acct_bench", strconv.FormatUint(id, 10), 1_000_000, 60_000, LeaseMetadata{})
			if lease.Acquired {
				store.ReleaseLease(lease.LeaseID)
			}
		}
	})
}
