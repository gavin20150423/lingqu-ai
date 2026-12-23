package medialibrary

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/mediastore"
	"github.com/lib/pq"
)

type Asset struct {
	ID                  string    `json:"id"`
	Backend             string    `json:"-"`
	Name                string    `json:"name"`
	Folder              string    `json:"folder"`
	Kind                string    `json:"kind"`
	MIME                string    `json:"mime"`
	Size                int64     `json:"size_bytes"`
	Favorite            bool      `json:"favorite"`
	Prompt              string    `json:"prompt"`
	Job                 string    `json:"job_id,omitempty"`
	Created             time.Time `json:"created_at"`
	Thumbnail           bool      `json:"has_thumbnail"`
	Source              string    `json:"source"`
	VideoReferenceReady bool      `json:"video_reference_ready"`
}

type Query struct {
	Page, Size         int
	Folder, Text, Kind string
	Favorite           bool
}

type Page struct {
	Items   []Asset  `json:"items"`
	Total   int      `json:"total"`
	Folders []string `json:"folders"`
	Usage   Usage    `json:"usage"`
}

type Changes struct {
	Name     *string `json:"name"`
	Folder   *string `json:"folder"`
	Favorite *bool   `json:"favorite"`
}

func Key(uid int64, id string) string { return fmt.Sprintf("u%d/%s", uid, id) }

func valid(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}
func validName(s string) bool {
	return valid(s, 160) && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "/\\")
}

const fields = `id,backend,name,folder,kind,mime,size_bytes,favorite,prompt,COALESCE(job_id,''),created_at,thumbnail IS NOT NULL`

func scan(row interface{ Scan(...any) error }) (Asset, error) {
	a := Asset{Source: "upload"}
	err := row.Scan(&a.ID, &a.Backend, &a.Name, &a.Folder, &a.Kind, &a.MIME, &a.Size, &a.Favorite, &a.Prompt, &a.Job, &a.Created, &a.Thumbnail)
	if a.Job != "" {
		a.Source = "video"
	}
	return a, err
}

func (l *Library) Get(ctx context.Context, uid int64, id string) (Asset, error) {
	return scan(l.DB.QueryRowContext(ctx, `SELECT `+fields+` FROM media_assets WHERE user_id=$1 AND id=$2`, uid, id))
}

func (l *Library) ByJob(ctx context.Context, uid int64, job string) (Asset, error) {
	return scan(l.DB.QueryRowContext(ctx, `SELECT `+fields+` FROM media_assets WHERE user_id=$1 AND job_id=$2`, uid, job))
}

// Resolve one history page in a single owner-scoped read. There is no FK to
// the source task; a saved copy remains available after the result expires.
func (l *Library) SavedJobs(ctx context.Context, uid int64, ids []string) (map[string]string, error) {
	rows, err := l.DB.QueryContext(ctx, "SELECT job_id,id FROM media_assets WHERE user_id=$1 AND job_id=ANY($2::text[])", uid, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	saved := make(map[string]string, len(ids))
	for rows.Next() {
		var job, id string
		if err = rows.Scan(&job, &id); err != nil {
			return nil, err
		}
		saved[job] = id
	}
	return saved, rows.Err()
}

func (l *Library) List(ctx context.Context, uid int64, q Query) (Page, error) {
	p := Page{Items: []Asset{}, Folders: []string{}}
	if q.Size < 1 || q.Size > 100 || q.Page < 1 || q.Page > 1_000_000 || !valid(q.Text, 200) || !valid(q.Folder, 64) || !valid(q.Kind, 10) {
		return p, ErrInput
	}
	var err error
	p.Usage, err = l.Settings(ctx, uid, "", nil)
	if err != nil {
		return p, err
	}
	folderRows, err := l.DB.QueryContext(ctx, `SELECT DISTINCT folder FROM media_assets WHERE user_id=$1 AND folder<>'' ORDER BY folder`, uid)
	if err != nil {
		return p, err
	}
	defer func() { _ = folderRows.Close() }()
	for folderRows.Next() {
		var f string
		if err = folderRows.Scan(&f); err != nil {
			return p, err
		}
		p.Folders = append(p.Folders, f)
	}
	if err = folderRows.Err(); err != nil {
		return p, err
	}
	const filter = ` FROM media_assets WHERE user_id=$1 AND ($2='' OR kind=$2) AND ($3='' OR folder=$3) AND (NOT $4 OR favorite)
 AND ($5='' OR strpos(lower(name||' '||prompt),lower($5))>0)`
	args := []any{uid, q.Kind, q.Folder, q.Favorite, strings.TrimSpace(q.Text)}
	if err = l.DB.QueryRowContext(ctx, "SELECT count(*)"+filter, args...).Scan(&p.Total); err != nil {
		return p, err
	}
	rows, err := l.DB.QueryContext(ctx, "SELECT "+fields+filter+" ORDER BY created_at DESC,id LIMIT $6 OFFSET $7", append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		return p, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		a, e := scan(rows)
		if e != nil {
			return p, e
		}
		p.Items = append(p.Items, a)
	}
	return p, rows.Err()
}

func (l *Library) Save(ctx context.Context, uid int64, a Asset, thumbnail []byte, store mediastore.Store, src io.Reader) (Asset, error) {
	a.Name = strings.TrimSpace(a.Name)
	a.Folder = strings.TrimSpace(a.Folder)
	if !validName(a.Name) || !valid(a.Folder, 64) || utf8.RuneCountInString(a.Prompt) > 5000 || strings.ContainsRune(a.Prompt, 0) || a.Size <= 0 || a.Size > l.MaxUpload || a.Job != "" && a.Kind != "video" {
		return Asset{}, ErrInput
	}
	u, err := l.Settings(ctx, uid, "", nil)
	if err != nil {
		return Asset{}, err
	}
	if u.Storage-u.Used < a.Size {
		return Asset{}, ErrCapacity
	}
	raw := make([]byte, 16)
	if _, err = rand.Read(raw); err != nil {
		return Asset{}, mediastore.ErrStorage
	}
	a.ID = hex.EncodeToString(raw)
	key := Key(uid, a.ID)
	if err = store.Put(ctx, key, src, a.Size, a.MIME); err != nil {
		return Asset{}, err
	}
	saved := false
	defer func() {
		if !saved {
			cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			// An acknowledgement may be lost after a successful COMMIT.
			if _, e := l.Get(cleanup, uid, a.ID); errors.Is(e, sql.ErrNoRows) {
				_ = store.Delete(cleanup, key)
			}
		}
	}()
	tx, err := l.lock(ctx, uid)
	if err != nil {
		return Asset{}, err
	}
	defer func() { _ = tx.Rollback() }()
	u, err = l.usage(ctx, tx, uid)
	if err != nil {
		return Asset{}, err
	}
	if u.Storage-u.Used < a.Size {
		return Asset{}, ErrCapacity
	}
	result, err := scan(tx.QueryRowContext(ctx, `INSERT INTO media_assets(id,user_id,backend,name,folder,kind,mime,size_bytes,prompt,job_id,thumbnail)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11) RETURNING `+fields, a.ID, uid, store.Backend(), a.Name, a.Folder, a.Kind, a.MIME, a.Size, a.Prompt, a.Job, thumbnail))
	if err != nil {
		return Asset{}, err
	}
	err = tx.Commit()
	saved = err == nil
	return result, err
}

func (l *Library) Edit(ctx context.Context, uid int64, id string, ch Changes) (Asset, error) {
	if ch.Name != nil {
		*ch.Name = strings.TrimSpace(*ch.Name)
		if !validName(*ch.Name) {
			return Asset{}, ErrInput
		}
	}
	if ch.Folder != nil {
		*ch.Folder = strings.TrimSpace(*ch.Folder)
		if !valid(*ch.Folder, 64) {
			return Asset{}, ErrInput
		}
	}
	return scan(l.DB.QueryRowContext(ctx, `UPDATE media_assets SET name=COALESCE($3,name),folder=COALESCE($4,folder),favorite=COALESCE($5,favorite) WHERE user_id=$1 AND id=$2 RETURNING `+fields, uid, id, ch.Name, ch.Folder, ch.Favorite))
}

func (l *Library) Delete(ctx context.Context, uid int64, id string, store mediastore.Store) error {
	// Remove the object first. If the store fails the entry is still visible for retry.
	a, err := l.Get(ctx, uid, id)
	if err != nil {
		return err
	}
	if store == nil || store.Backend() != a.Backend {
		return mediastore.ErrStorage
	}
	if err = store.Delete(ctx, Key(uid, id)); err != nil {
		return err
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = l.DB.ExecContext(cleanup, "DELETE FROM media_assets WHERE user_id=$1 AND id=$2", uid, id)
	return err
}

func (l *Library) Thumbnail(ctx context.Context, uid int64, id string) ([]byte, error) {
	var b []byte
	err := l.DB.QueryRowContext(ctx, "SELECT thumbnail FROM media_assets WHERE user_id=$1 AND id=$2 AND thumbnail IS NOT NULL", uid, id).Scan(&b)
	return b, err
}

func (l *Library) Poster(ctx context.Context, uid int64, id string, b []byte) (Asset, error) {
	return scan(l.DB.QueryRowContext(ctx, `UPDATE media_assets SET thumbnail=COALESCE(thumbnail,$3) WHERE user_id=$1 AND id=$2 AND kind IN ('image','video') RETURNING `+fields, uid, id, b))
}
