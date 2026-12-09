package outbox

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Relay struct {
	pool *pgxpool.Pool
	cl   *kgo.Client
}

func NewRelay(pool *pgxpool.Pool, brokers []string) (*Relay, error) {
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
	)
	if err != nil {
		return nil, err
	}
	return &Relay{pool: pool, cl: cl}, nil
}

func (r *Relay) Run(ctx context.Context) error {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			r.cl.Close()
			return nil
		case <-t.C:
			for {
				n, err := r.flush(ctx, 100)
				if err != nil {
					slog.ErrorContext(ctx, "outbox flush", "err", err)
					break
				}
				if n < 100 {
					break
				}
			}
		}
	}
}

func (r *Relay) flush(ctx context.Context, limit int) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`SELECT id, topic, key, payload FROM outbox
		 WHERE published_at IS NULL ORDER BY id LIMIT $1
		 FOR UPDATE SKIP LOCKED`, limit)
	if err != nil {
		return 0, err
	}
	var ids []int64
	var recs []*kgo.Record
	for rows.Next() {
		var id int64
		var topic, key string
		var payload []byte
		if err := rows.Scan(&id, &topic, &key, &payload); err != nil {
			return 0, err
		}
		ids = append(ids, id)
		recs = append(recs, &kgo.Record{
			Topic: topic, Key: []byte(key), Value: payload,
			Headers: []kgo.RecordHeader{{Key: "event_id", Value: []byte(strconv.FormatInt(id, 10))}},
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(recs) == 0 {
		return 0, err
	}

	if err := r.cl.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE outbox SET published_at=now() WHERE id = ANY($1)`, ids); err != nil {
		return 0, err
	}
	return len(recs), tx.Commit(ctx)
}
