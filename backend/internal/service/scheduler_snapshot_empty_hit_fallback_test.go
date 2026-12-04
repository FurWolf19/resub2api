//go:build unit

package service

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// #4772: an empty snapshot is treated as a hit, so a pod whose snapshot is an
// empty set never falls back to the database and reports "No available
// accounts" even though the configured pool is not empty.

type snapshotEmptyHitCacheBase struct {
	SchedulerCache

	writeTokens atomic.Int32
	publishes   atomic.Int32
	published   []Account
}

func (c *snapshotEmptyHitCacheBase) CaptureBucketWriteToken(_ context.Context, bucket SchedulerBucket) (SchedulerBucketWriteToken, error) {
	c.writeTokens.Add(1)
	return SchedulerBucketWriteToken{Bucket: bucket, Epoch: 1}, nil
}

func (c *snapshotEmptyHitCacheBase) SetSnapshot(_ context.Context, _ SchedulerBucket, _ SchedulerBucketWriteToken, accounts []Account) error {
	c.publishes.Add(1)
	c.published = accounts
	return nil
}

// snapshotEmptyHitValuesCache exercises the GetSnapshotValues path, which can
// return a nil slice, an empty slice, or a non-empty slice.
type snapshotEmptyHitValuesCache struct {
	snapshotEmptyHitCacheBase
	reads  atomic.Int32
	values []Account
}

func (c *snapshotEmptyHitValuesCache) GetSnapshotValues(context.Context, SchedulerBucket) ([]Account, bool, error) {
	c.reads.Add(1)
	return c.values, true, nil
}

// snapshotEmptyHitPointerCache exercises the GetSnapshot path.
type snapshotEmptyHitPointerCache struct {
	snapshotEmptyHitCacheBase
	reads    atomic.Int32
	pointers []*Account
}

func (c *snapshotEmptyHitPointerCache) GetSnapshot(context.Context, SchedulerBucket) ([]*Account, bool, error) {
	c.reads.Add(1)
	return c.pointers, true, nil
}

type snapshotEmptyHitRepo struct {
	AccountRepository

	calls    atomic.Int32
	accounts []Account
	err      error
}

func (r *snapshotEmptyHitRepo) ListModelAvailabilityCandidates(context.Context, *int64, []string, bool) ([]Account, error) {
	r.calls.Add(1)
	return r.accounts, r.err
}

// snapshotEmptyHitBlockingRepo holds the load open until release is closed.
type snapshotEmptyHitBlockingRepo struct {
	AccountRepository

	calls    atomic.Int32
	release  chan struct{}
	accounts []Account
}

func (r *snapshotEmptyHitBlockingRepo) ListModelAvailabilityCandidates(ctx context.Context, _ *int64, _ []string, _ bool) ([]Account, error) {
	r.calls.Add(1)
	select {
	case <-r.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return r.accounts, nil
}

func newSnapshotEmptyHitService(cache SchedulerCache, repo AccountRepository) *SchedulerSnapshotService {
	return NewSchedulerSnapshotService(cache, nil, repo, nil, &config.Config{
		RunMode: config.RunModeStandard,
		Gateway: config.GatewayConfig{Scheduling: config.GatewaySchedulingConfig{
			DbFallbackEnabled: true,
		}},
	})
}

func schedulableEmptyHitAccounts(ids ...int64) []Account {
	accounts := make([]Account, 0, len(ids))
	for _, id := range ids {
		accounts = append(accounts, Account{
			ID:          id,
			Name:        "empty-hit",
			Platform:    PlatformOpenAI,
			Status:      StatusActive,
			Schedulable: true,
		})
	}
	return accounts
}

// AC-C1: GetSnapshotValues returns an empty slice with hit=true.
func TestSchedulerSnapshotEmptyValuesHitFallsBackToDB(t *testing.T) {
	cache := &snapshotEmptyHitValuesCache{values: []Account{}}
	repo := &snapshotEmptyHitRepo{accounts: schedulableEmptyHitAccounts(8101)}
	svc := newSnapshotEmptyHitService(cache, repo)
	groupID := int64(81)

	accounts, _, err := svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(8101), accounts[0].ID)
	require.Equal(t, int32(1), repo.calls.Load())
	require.Equal(t, int32(1), cache.reads.Load())
}

// AC-C2: the pointer snapshot path returns an empty slice with hit=true.
func TestSchedulerSnapshotEmptyPointerHitFallsBackToDB(t *testing.T) {
	cache := &snapshotEmptyHitPointerCache{pointers: []*Account{}}
	repo := &snapshotEmptyHitRepo{accounts: schedulableEmptyHitAccounts(8201, 8202)}
	svc := newSnapshotEmptyHitService(cache, repo)
	groupID := int64(82)

	accounts, _, err := svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
	require.NoError(t, err)
	require.Len(t, accounts, 2)
	require.Equal(t, int32(1), repo.calls.Load())
	require.Equal(t, int32(1), cache.reads.Load())
}

// AC-C3: an empty snapshot hit and an empty database still produce one query
// and an empty, error-free result.
func TestSchedulerSnapshotEmptyHitAndEmptyDBStillQueriesDB(t *testing.T) {
	cache := &snapshotEmptyHitValuesCache{values: nil}
	repo := &snapshotEmptyHitRepo{}
	svc := newSnapshotEmptyHitService(cache, repo)
	groupID := int64(83)

	accounts, _, err := svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
	require.NoError(t, err)
	require.Empty(t, accounts)
	require.Equal(t, int32(1), repo.calls.Load())
}

// AC-C4: concurrent empty hits coalesce into one database load.
func TestSchedulerSnapshotConcurrentEmptyHitsShareOneDBLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := &snapshotEmptyHitValuesCache{values: []Account{}}
		repo := &snapshotEmptyHitBlockingRepo{
			release:  make(chan struct{}),
			accounts: schedulableEmptyHitAccounts(8401),
		}
		svc := newSnapshotEmptyHitService(cache, repo)
		groupID := int64(84)

		const callers = 8
		results := make([][]Account, callers)
		errs := make([]error, callers)
		var wg sync.WaitGroup
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], _, errs[i] = svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
			}(i)
		}
		synctest.Wait()

		require.Equal(t, int32(callers), cache.reads.Load())
		require.Equal(t, int32(1), repo.calls.Load(), "empty hits must coalesce into one DB load")

		close(repo.release)
		wg.Wait()

		require.Equal(t, int32(1), repo.calls.Load())
		for i := 0; i < callers; i++ {
			require.NoError(t, errs[i])
			require.Len(t, results[i], 1)
			require.Equal(t, int64(8401), results[i][0].ID)
		}
	})
}

// F3: an empty snapshot hit that also returns an empty database result is
// negatively cached, so repeated serial calls do not hit the database again
// within the TTL.
func TestSchedulerSnapshotEmptyHitNegativeCacheSuppressesRepeatedDBLoads(t *testing.T) {
	cache := &snapshotEmptyHitValuesCache{values: []Account{}}
	repo := &snapshotEmptyHitRepo{}
	svc := newSnapshotEmptyHitService(cache, repo)
	groupID := int64(85)

	for i := 0; i < 3; i++ {
		accounts, _, err := svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
		require.NoError(t, err)
		require.Empty(t, accounts)
	}
	require.Equal(t, int32(1), repo.calls.Load(), "empty results must be negatively cached for the TTL")
}

// F4: the shared fallback timeout must surface an error instead of blocking the
// caller indefinitely.
func TestSchedulerSnapshotEmptyHitFallbackTimeoutReturnsError(t *testing.T) {
	cache := &snapshotEmptyHitValuesCache{values: []Account{}}
	repo := &snapshotEmptyHitBlockingRepo{
		release:  make(chan struct{}),
		accounts: schedulableEmptyHitAccounts(8601),
	}
	svc := newSnapshotEmptyHitService(cache, repo)
	svc.cfg.Gateway.Scheduling.DbFallbackTimeoutSeconds = 1
	groupID := int64(86)

	start := time.Now()
	accounts, _, err := svc.ListSchedulableAccounts(context.Background(), &groupID, PlatformOpenAI, false)
	require.Error(t, err, "a blocked fallback must time out with an error")
	require.Empty(t, accounts)
	require.Less(t, time.Since(start), 5*time.Second, "the shared fallback timeout must be bounded")
	require.Equal(t, int32(1), repo.calls.Load())
}
