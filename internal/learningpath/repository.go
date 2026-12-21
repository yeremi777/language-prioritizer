package learningpath

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yeremi777/language-prioritizer/internal/httpx"
)

const nodeColumns = `id, path_id, parent_id, node_type, title, description, position, source_title, source_url,
	notes, skill_tags, optional, repeatable, archived, completed_at, created_at`

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) Repository { return Repository{pool: pool} }

func (r Repository) write(ctx context.Context, learnerID string, fn func(tx pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT 1 FROM learners WHERE id = $1 FOR UPDATE", learnerID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (r Repository) read(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, fn)
}

func (r Repository) CreatePath(ctx context.Context, learnerID string, input NewPath) (Path, error) {
	input, err := input.validate()
	if err != nil {
		return Path{}, err
	}
	var path Path
	err = r.write(ctx, learnerID, func(tx pgx.Tx) error {
		var participates bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM learner_languages WHERE learner_id = $1 AND language_code = $2)", learnerID, input.LanguageCode).Scan(&participates); err != nil {
			return err
		}
		if !participates {
			return httpx.Invalid(httpx.NewFieldError("language_code", "The learner must have a participation in this language."))
		}
		return tx.QueryRow(ctx, `INSERT INTO learning_paths (learner_id, language_code, title, description) VALUES ($1, $2, $3, $4)
			RETURNING id, language_code, title, description, archived`, learnerID, input.LanguageCode, input.Title, input.Description).
			Scan(&path.ID, &path.LanguageCode, &path.Title, &path.Description, &path.Archived)
	})
	return path, err
}

func (r Repository) Paths(ctx context.Context, learnerID, languageCode string) ([]Path, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, language_code, title, description, archived FROM learning_paths
		WHERE learner_id = $1 AND ($2 = '' OR language_code = $2) ORDER BY language_code, title, id`, learnerID, languageCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := []Path{}
	for rows.Next() {
		var p Path
		if err := rows.Scan(&p.ID, &p.LanguageCode, &p.Title, &p.Description, &p.Archived); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

func (r Repository) Path(ctx context.Context, learnerID, id string) (Path, error) {
	var path Path
	err := r.read(ctx, func(tx pgx.Tx) error {
		var err error
		path, err = ownedPath(ctx, tx, learnerID, id, false)
		return err
	})
	return path, err
}

func (r Repository) UpdatePath(ctx context.Context, learnerID, id string, change PathChange) (Path, error) {
	var path Path
	err := r.write(ctx, learnerID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT 1 FROM learners WHERE id = $1 FOR UPDATE", learnerID); err != nil {
			return err
		}
		current, err := ownedPath(ctx, tx, learnerID, id, true)
		if err != nil {
			return err
		}
		if path, err = change.apply(current); err != nil {
			return err
		}
		if path.Archived && !current.Archived {
			var selected bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM learner_languages WHERE learning_path_id = $1)", id).Scan(&selected); err != nil {
				return err
			}
			if selected {
				return ErrPathSelected
			}
		}
		_, err = tx.Exec(ctx, "UPDATE learning_paths SET title = $2, description = $3, archived = $4, updated_at = now() WHERE id = $1", id, path.Title, path.Description, path.Archived)
		return err
	})
	return path, err
}

func (r Repository) AddNode(ctx context.Context, learnerID, pathID string, input NewNode) (Node, error) {
	var result Node
	err := r.write(ctx, learnerID, func(tx pgx.Tx) error {
		if _, err := ownedPath(ctx, tx, learnerID, pathID, true); err != nil {
			return err
		}
		nodes, err := loadNodes(ctx, tx, pathID)
		if err != nil {
			return err
		}
		n, err := input.resolve(appendPosition(nodes, input.ParentID))
		if err != nil {
			return err
		}
		if err := checkParent(nodes, n); err != nil {
			return err
		}
		n.PathID = pathID
		n.PrerequisiteIDs = []string{}
		err = tx.QueryRow(ctx, `INSERT INTO learning_nodes (path_id, parent_id, node_type, title, description, position,
			source_title, source_url, notes, skill_tags, optional, repeatable) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			RETURNING id, created_at`, pathID, n.ParentID, n.Type, n.Title, n.Description, n.Position, n.SourceTitle, n.SourceURL,
			n.Notes, n.SkillTags, n.Optional, n.Repeatable).Scan(&n.ID, &n.createdAt)
		if err != nil {
			return err
		}
		nodes = append(nodes, n)
		if unsatisfiable(nodes) {
			return ErrCycle
		}
		result = view(nodes, n.ID)
		return nil
	})
	return result, err
}

func (r Repository) Nodes(ctx context.Context, learnerID, pathID string) ([]Node, error) {
	var nodes []Node
	err := r.read(ctx, func(tx pgx.Tx) error {
		if _, err := ownedPath(ctx, tx, learnerID, pathID, false); err != nil {
			return err
		}
		loaded, err := loadNodes(ctx, tx, pathID)
		nodes = treeOrder(withEligibility(loaded))
		return err
	})
	return nodes, err
}

func (r Repository) Node(ctx context.Context, learnerID, id string) (Node, error) {
	var result Node
	err := r.read(ctx, func(tx pgx.Tx) error {
		pathID, err := pathOfNode(ctx, tx, learnerID, id)
		if err != nil {
			return err
		}
		nodes, err := loadNodes(ctx, tx, pathID)
		result = view(nodes, id)
		return err
	})
	return result, err
}

func (r Repository) UpdateNode(ctx context.Context, learnerID, id string, change NodeChange) (Node, error) {
	var result Node
	err := r.write(ctx, learnerID, func(tx pgx.Tx) error {
		nodes, pathID, err := lockedNodes(ctx, tx, learnerID, id)
		if err != nil {
			return err
		}
		i := position(nodes, id)
		next, err := change.apply(nodes[i], func(parentID *string) int { return appendPosition(nodes, parentID) })
		if err != nil {
			return err
		}
		if err := checkParent(nodes, next); err != nil {
			return err
		}
		nodes[i] = next
		if unsatisfiable(nodes) {
			return ErrCycle
		}
		if _, err := tx.Exec(ctx, `UPDATE learning_nodes SET parent_id = $2, node_type = $3, title = $4, description = $5, position = $6,
			source_title = $7, source_url = $8, notes = $9, skill_tags = $10, optional = $11, repeatable = $12, archived = $13, updated_at = now()
			WHERE id = $1 AND path_id = $14`, id, next.ParentID, next.Type, next.Title, next.Description, next.Position, next.SourceTitle,
			next.SourceURL, next.Notes, next.SkillTags, next.Optional, next.Repeatable, next.Archived, pathID); err != nil {
			return err
		}
		result = view(nodes, id)
		return nil
	})
	return result, err
}

func (r Repository) AddPrerequisite(ctx context.Context, learnerID, nodeID, prerequisiteID string) (Node, error) {
	var result Node
	err := r.write(ctx, learnerID, func(tx pgx.Tx) error {
		nodes, pathID, err := lockedNodes(ctx, tx, learnerID, nodeID)
		if err != nil {
			return err
		}
		i, p := position(nodes, nodeID), position(nodes, prerequisiteID)
		switch {
		case prerequisiteID == nodeID:
			return httpx.Invalid(httpx.NewFieldError("prerequisite_id", "Must be a different node."))
		case p < 0:
			return httpx.Invalid(httpx.NewFieldError("prerequisite_id", "Must be a node of the same path."))
		}
		if !slices.Contains(nodes[i].PrerequisiteIDs, prerequisiteID) {
			nodes[i].PrerequisiteIDs = append(append([]string{}, nodes[i].PrerequisiteIDs...), prerequisiteID)
			if unsatisfiable(nodes) {
				return ErrCycle
			}
			if _, err := tx.Exec(ctx, "INSERT INTO learning_node_prerequisites (path_id, node_id, prerequisite_id) VALUES ($1, $2, $3)", pathID, nodeID, prerequisiteID); err != nil {
				return err
			}
		}
		result = view(nodes, nodeID)
		return nil
	})
	return result, err
}

func (r Repository) RemovePrerequisite(ctx context.Context, learnerID, nodeID, prerequisiteID string) error {
	return r.write(ctx, learnerID, func(tx pgx.Tx) error {
		if _, err := pathOfNode(ctx, tx, learnerID, nodeID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "DELETE FROM learning_node_prerequisites WHERE node_id = $1 AND prerequisite_id = $2", nodeID, prerequisiteID)
		return err
	})
}

func (r Repository) SetCompletion(ctx context.Context, learnerID, nodeID string, completed bool) (Node, error) {
	var result Node
	err := r.write(ctx, learnerID, func(tx pgx.Tx) error {
		pathID, err := pathOfNode(ctx, tx, learnerID, nodeID)
		if err != nil {
			return err
		}
		nodes, err := loadNodes(ctx, tx, pathID)
		if err != nil {
			return err
		}
		i := position(nodes, nodeID)
		if nodes[i].Type.IsGroup() {
			return httpx.Invalid(httpx.NewFieldError("node_type", "Only an activity can be completed."))
		}
		query := "UPDATE learning_nodes SET completed_at = now(), updated_at = now() WHERE id = $1 AND completed_at IS NULL RETURNING completed_at"
		if !completed {
			query = "UPDATE learning_nodes SET completed_at = NULL, updated_at = now() WHERE id = $1 AND completed_at IS NOT NULL RETURNING completed_at"
		}
		var completedAt *time.Time
		switch err := tx.QueryRow(ctx, query, nodeID).Scan(&completedAt); {
		case err == nil:
			nodes[i].CompletedAt = completedAt
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		result = view(nodes, nodeID)
		return nil
	})
	return result, err
}

func (r Repository) EligibleActivities(ctx context.Context, learnerID, languageCode string) ([]Node, error) {
	var eligible []Node
	err := r.read(ctx, func(tx pgx.Tx) error {
		var err error
		eligible, err = EligibleActivitiesTx(ctx, tx, learnerID, languageCode)
		return err
	})
	return eligible, err
}

func EligibleActivitiesTx(ctx context.Context, tx pgx.Tx, learnerID, languageCode string) ([]Node, error) {
	eligible := []Node{}
	var pathID *string
	err := tx.QueryRow(ctx, "SELECT learning_path_id FROM learner_languages WHERE learner_id = $1 AND language_code = $2", learnerID, languageCode).Scan(&pathID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil || pathID == nil {
		return eligible, err
	}
	nodes, err := loadNodes(ctx, tx, *pathID)
	if err != nil {
		return nil, err
	}
	for _, n := range treeOrder(withEligibility(nodes)) {
		if n.Eligible {
			eligible = append(eligible, n)
		}
	}
	return eligible, nil
}

func ownedPath(ctx context.Context, tx pgx.Tx, learnerID, id string, lock bool) (Path, error) {
	query := "SELECT id, language_code, title, description, archived FROM learning_paths WHERE id = $1 AND learner_id = $2"
	if lock {
		query += " FOR UPDATE"
	}
	var p Path
	err := tx.QueryRow(ctx, query, id, learnerID).Scan(&p.ID, &p.LanguageCode, &p.Title, &p.Description, &p.Archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return Path{}, ErrNotFound
	}
	return p, err
}

func pathOfNode(ctx context.Context, tx pgx.Tx, learnerID, nodeID string) (string, error) {
	var pathID string
	err := tx.QueryRow(ctx, "SELECT n.path_id FROM learning_nodes n JOIN learning_paths p ON p.id = n.path_id WHERE n.id = $1 AND p.learner_id = $2", nodeID, learnerID).Scan(&pathID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return pathID, err
}

func lockedNodes(ctx context.Context, tx pgx.Tx, learnerID, nodeID string) ([]Node, string, error) {
	pathID, err := pathOfNode(ctx, tx, learnerID, nodeID)
	if err != nil {
		return nil, "", err
	}
	if _, err := ownedPath(ctx, tx, learnerID, pathID, true); err != nil {
		return nil, "", err
	}
	nodes, err := loadNodes(ctx, tx, pathID)
	return nodes, pathID, err
}

func loadNodes(ctx context.Context, tx pgx.Tx, pathID string) ([]Node, error) {
	rows, err := tx.Query(ctx, "SELECT "+nodeColumns+" FROM learning_nodes WHERE path_id = $1", pathID)
	if err != nil {
		return nil, err
	}
	nodes := []Node{}
	for rows.Next() {
		n := Node{PrerequisiteIDs: []string{}}
		if err := rows.Scan(&n.ID, &n.PathID, &n.ParentID, &n.Type, &n.Title, &n.Description, &n.Position, &n.SourceTitle,
			&n.SourceURL, &n.Notes, &n.SkillTags, &n.Optional, &n.Repeatable, &n.Archived, &n.CompletedAt, &n.createdAt); err != nil {
			rows.Close()
			return nil, err
		}
		nodes = append(nodes, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	edges, err := tx.Query(ctx, "SELECT node_id, prerequisite_id FROM learning_node_prerequisites WHERE path_id = $1 ORDER BY node_id, prerequisite_id", pathID)
	if err != nil {
		return nil, err
	}
	defer edges.Close()
	byID := make(map[string]int, len(nodes))
	for i, n := range nodes {
		byID[n.ID] = i
	}
	for edges.Next() {
		var nodeID, prerequisiteID string
		if err := edges.Scan(&nodeID, &prerequisiteID); err != nil {
			return nil, err
		}
		nodes[byID[nodeID]].PrerequisiteIDs = append(nodes[byID[nodeID]].PrerequisiteIDs, prerequisiteID)
	}
	return nodes, edges.Err()
}

func view(nodes []Node, id string) Node {
	n := nodes[position(nodes, id)]
	n.Eligible = newIndex(nodes).eligible(id)
	return n
}

func position(nodes []Node, id string) int {
	for i, n := range nodes {
		if n.ID == id {
			return i
		}
	}
	return -1
}

func appendPosition(nodes []Node, parentID *string) int {
	last := 0
	for _, n := range nodes {
		if samePointer(n.ParentID, parentID) && n.Position > last {
			last = n.Position
		}
	}
	return last + 1
}
