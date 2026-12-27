package core

import "context"

// UpstreamBatch refreshes each source once during an update or staleness check.
// Its zero value is ready to use. Create a new batch for each user operation so
// the next operation sees fresh upstream commits. Use it sequentially.
type UpstreamBatch struct {
	repositories map[string]upstreamRepository
}

type upstreamRepository struct {
	dir string
	err error
}

func (b *UpstreamBatch) repositoryCtx(ctx context.Context, source string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if result, ok := b.repositories[source]; ok {
		return result.dir, result.err
	}
	if b.repositories == nil {
		b.repositories = make(map[string]upstreamRepository)
	}
	dir, err := ensureBareClone(ctx, source)
	// Share failures too: an unavailable source should only incur one network
	// attempt per operation, while every affected skill still gets its error.
	if ctx.Err() == nil {
		b.repositories[source] = upstreamRepository{dir: dir, err: err}
	}
	return dir, err
}
