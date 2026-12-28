package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type officialSkillRepository struct {
	db *sql.DB
}

func NewOfficialSkillRepository(db *sql.DB) service.OfficialSkillRepository {
	return &officialSkillRepository{db: db}
}

const selectOfficialSkillMetaColumns = `
SELECT id, slug, display_name, description, category,
       version, changelog, enabled, recommended, sort_order,
       package_size, content_sha256, file_count,
       created_at, updated_at
FROM official_skills
`

const selectOfficialSkillFullColumns = `
SELECT id, slug, display_name, description, category,
       version, changelog, enabled, recommended, sort_order,
       package_bytes, package_size, content_sha256, file_count,
       created_at, updated_at
FROM official_skills
`

func isOfficialSkillUniqueViolation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && string(pqErr.Code) == "23505"
}

func scanOfficialSkillMeta(scanner interface{ Scan(dest ...any) error }) (service.OfficialSkillRecord, error) {
	var rec service.OfficialSkillRecord
	err := scanner.Scan(
		&rec.ID, &rec.Slug, &rec.DisplayName, &rec.Description, &rec.Category,
		&rec.Version, &rec.Changelog, &rec.Enabled, &rec.Recommended, &rec.SortOrder,
		&rec.PackageSize, &rec.ContentSHA256, &rec.FileCount,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	return rec, err
}

func scanOfficialSkillFull(scanner interface{ Scan(dest ...any) error }) (*service.OfficialSkillRecord, error) {
	var rec service.OfficialSkillRecord
	err := scanner.Scan(
		&rec.ID, &rec.Slug, &rec.DisplayName, &rec.Description, &rec.Category,
		&rec.Version, &rec.Changelog, &rec.Enabled, &rec.Recommended, &rec.SortOrder,
		&rec.PackageBytes, &rec.PackageSize, &rec.ContentSHA256, &rec.FileCount,
		&rec.CreatedAt, &rec.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *officialSkillRepository) ListPublic(ctx context.Context) ([]service.OfficialSkillRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	rows, err := r.db.QueryContext(ctx, selectOfficialSkillMetaColumns+`
		WHERE enabled = TRUE
		ORDER BY recommended DESC, sort_order DESC, updated_at DESC, id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.OfficialSkillRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOfficialSkillMeta(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *officialSkillRepository) ListAdmin(ctx context.Context, filter service.OfficialSkillAdminListFilter) ([]service.OfficialSkillRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if filter.Enabled != nil {
		args = append(args, *filter.Enabled)
		clauses = append(clauses, fmt.Sprintf("enabled = $%d", len(args)))
	}
	if filter.Category != "" {
		args = append(args, filter.Category)
		clauses = append(clauses, fmt.Sprintf("LOWER(category) = LOWER($%d)", len(args)))
	}
	if filter.Search != "" {
		args = append(args, "%"+filter.Search+"%")
		idx := len(args)
		clauses = append(clauses, fmt.Sprintf("(slug ILIKE $%d OR display_name ILIKE $%d OR description ILIKE $%d OR category ILIKE $%d)", idx, idx, idx, idx))
	}

	query := selectOfficialSkillMetaColumns
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY recommended DESC, sort_order DESC, updated_at DESC, id DESC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]service.OfficialSkillRecord, 0)
	for rows.Next() {
		rec, scanErr := scanOfficialSkillMeta(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *officialSkillRepository) GetByID(ctx context.Context, id int64) (*service.OfficialSkillRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return scanOfficialSkillFull(r.db.QueryRowContext(ctx, selectOfficialSkillFullColumns+` WHERE id = $1`, id))
}

func (r *officialSkillRepository) GetBySlug(ctx context.Context, slug string) (*service.OfficialSkillRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	return scanOfficialSkillFull(r.db.QueryRowContext(ctx, selectOfficialSkillFullColumns+` WHERE slug = $1`, slug))
}

func (r *officialSkillRepository) Create(ctx context.Context, rec *service.OfficialSkillRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO official_skills (
			slug, display_name, description, category,
			version, changelog, enabled, recommended, sort_order,
			package_bytes, package_size, content_sha256, file_count,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4,
			$5, $6, $7, $8, $9,
			$10, $11, $12, $13,
			NOW(), NOW()
		)
		RETURNING id, created_at, updated_at
	`,
		rec.Slug, rec.DisplayName, rec.Description, rec.Category,
		rec.Version, rec.Changelog, rec.Enabled, rec.Recommended, rec.SortOrder,
		rec.PackageBytes, rec.PackageSize, rec.ContentSHA256, rec.FileCount,
	).Scan(&rec.ID, &rec.CreatedAt, &rec.UpdatedAt)
	if isOfficialSkillUniqueViolation(err) {
		return service.ErrOfficialSkillSlugConflict
	}
	return err
}

func (r *officialSkillRepository) Update(ctx context.Context, rec *service.OfficialSkillRecord) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	err := r.db.QueryRowContext(ctx, `
		UPDATE official_skills
		SET slug = $1,
		    display_name = $2,
		    description = $3,
		    category = $4,
		    version = $5,
		    changelog = $6,
		    enabled = $7,
		    recommended = $8,
		    sort_order = $9,
		    package_bytes = $10,
		    package_size = $11,
		    content_sha256 = $12,
		    file_count = $13,
		    updated_at = NOW()
		WHERE id = $14
		RETURNING updated_at
	`,
		rec.Slug, rec.DisplayName, rec.Description, rec.Category,
		rec.Version, rec.Changelog, rec.Enabled, rec.Recommended, rec.SortOrder,
		rec.PackageBytes, rec.PackageSize, rec.ContentSHA256, rec.FileCount,
		rec.ID,
	).Scan(&rec.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrOfficialSkillNotFound
	}
	if isOfficialSkillUniqueViolation(err) {
		return service.ErrOfficialSkillSlugConflict
	}
	return err
}

func (r *officialSkillRepository) SetEnabled(ctx context.Context, id int64, enabled bool) (*service.OfficialSkillRecord, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("database not initialized")
	}
	row := r.db.QueryRowContext(ctx, `
		UPDATE official_skills
		SET enabled = $1,
		    updated_at = NOW()
		WHERE id = $2
		RETURNING id, slug, display_name, description, category,
		          version, changelog, enabled, recommended, sort_order,
		          package_size, content_sha256, file_count,
		          created_at, updated_at
	`, enabled, id)
	rec, err := scanOfficialSkillMeta(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *officialSkillRepository) Delete(ctx context.Context, id int64) error {
	if r == nil || r.db == nil {
		return errors.New("database not initialized")
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM official_skills WHERE id = $1`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrOfficialSkillNotFound
	}
	return nil
}
