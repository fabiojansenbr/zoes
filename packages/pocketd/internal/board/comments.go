package board

import (
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pocketd/internal/proto"
)

func (s *Store) OpenCommentFiles(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	s.commentFiles = dir
	var last int64
	for {
		var id int64
		var name string
		var data []byte
		err := s.db.QueryRow(`SELECT id, name, data FROM ticket_comment_files WHERE id > ? AND storage_key = '' ORDER BY id LIMIT 1`, last).Scan(&id, &name, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		key, err := s.keepCommentFile(name, data)
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE ticket_comment_files SET storage_key = ?, size_bytes = ? WHERE id = ?`, key, len(data), id); err != nil {
			return err
		}
		last = id
	}
}

func validCommentFileName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 1024 && !strings.ContainsAny(name, "/\\\x00")
}

func (s *Store) keepCommentFile(name string, data []byte) (string, error) {
	if !validCommentFileName(name) {
		return "", ErrInvalid
	}
	dir, err := os.MkdirTemp(s.commentFiles, "inline-")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return filepath.ToSlash(filepath.Join(filepath.Base(dir), name)), nil
}

func (s *Store) Comments(id string) ([]proto.TicketComment, error) {
	rows, err := s.db.Query(`
		SELECT c.id, c.author, c.body, c.created_at, f.id, f.name,
			CASE WHEN f.storage_key = '' THEN length(f.data) ELSE f.size_bytes END, f.storage_key
		FROM ticket_comments c LEFT JOIN ticket_comment_files f ON f.comment_id = c.id
		WHERE c.ticket_id = ? ORDER BY c.id, f.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	comments := []proto.TicketComment{}
	for rows.Next() {
		var comment proto.TicketComment
		var fileID, size sql.NullInt64
		var name, storage sql.NullString
		if err := rows.Scan(&comment.ID, &comment.Author, &comment.Body, &comment.CreatedAt, &fileID, &name, &size, &storage); err != nil {
			return nil, err
		}
		if len(comments) == 0 || comments[len(comments)-1].ID != comment.ID {
			comments = append(comments, comment)
		}
		if fileID.Valid {
			last := &comments[len(comments)-1]
			last.Files = append(last.Files, proto.TicketCommentFile{ID: fileID.Int64, Name: name.String, Size: size.Int64, StorageKey: storage.String})
		}
	}
	return comments, rows.Err()
}

func (s *Store) Comment(id, request, author, body string, files []proto.CommentFileUpload, now time.Time) error {
	body = strings.TrimSpace(body)
	if len(body) > proto.MaxTicketComment || body == "" && len(files) == 0 {
		return ErrInvalid
	}
	remaining := proto.MaxCommentFileBytes
	inline := 0
	for _, file := range files {
		if !validCommentFileName(file.Name) || file.Stored == (file.Data != nil) {
			return ErrInvalid
		}
		if file.Stored {
			continue
		}
		inline++
		if inline > proto.MaxCommentFiles {
			return ErrInvalid
		}
		remaining -= len(file.Data)
		if remaining < 0 {
			return errors.New("Attachments must be 8 MiB or less in total")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.find(id) < 0 {
		return ErrUnknown
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var commentID int64
	err = tx.QueryRow(`
		INSERT INTO ticket_comments(ticket_id, request_id, author, body, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(request_id) DO NOTHING RETURNING id`, id, request, author, body, now.UnixMilli()).Scan(&commentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	for i, file := range files {
		storage, size, err := s.commentFileStorage(request, i, file)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO ticket_comment_files(comment_id, name, data, storage_key, size_bytes)
			VALUES (?, ?, COALESCE(?, X''), ?, ?)`, commentID, file.Name, file.Data, storage, size); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.wake()
	return nil
}

func (s *Store) commentFileStorage(request string, index int, file proto.CommentFileUpload) (string, int64, error) {
	if !file.Stored {
		if s.commentFiles == "" {
			return "", int64(len(file.Data)), nil
		}
		key, err := s.keepCommentFile(file.Name, file.Data)
		return key, int64(len(file.Data)), err
	}
	suffix, valid := strings.CutPrefix(request, "board-mutation-")
	if s.commentFiles == "" || !valid || suffix == "" || strings.Trim(suffix, "0123456789abcdef-") != "" {
		return "", 0, ErrInvalid
	}
	root, err := os.OpenRoot(s.commentFiles)
	if err != nil {
		return "", 0, err
	}
	defer root.Close()
	key := filepath.Join(request, strconv.Itoa(index), file.Name)
	info, err := root.Stat(key)
	if err != nil || !info.Mode().IsRegular() {
		return "", 0, errors.New("Could not find the staged attachment")
	}
	return filepath.ToSlash(key), info.Size(), nil
}

func (s *Store) CommentFile(ticket string, id int64) (name string, data []byte, err error) {
	var key string
	var size int64
	err = s.db.QueryRow(`
		SELECT f.name, f.data, f.storage_key, f.size_bytes FROM ticket_comment_files f JOIN ticket_comments c ON c.id = f.comment_id
		WHERE c.ticket_id = ? AND f.id = ?`, ticket, id).Scan(&name, &data, &key, &size)
	if errors.Is(err, sql.ErrNoRows) {
		err = errors.New("Attachment is no longer available")
	}
	if err != nil {
		return
	}
	if key != "" && size > proto.MaxCommentFileBytes {
		err = errors.New("Update Zoes to open this attachment")
		return
	}
	if key != "" && size > int64(len(data)) {
		root, openErr := os.OpenRoot(s.commentFiles)
		if openErr != nil {
			return "", nil, openErr
		}
		defer root.Close()
		file, openErr := root.Open(filepath.FromSlash(key))
		if openErr != nil {
			return "", nil, openErr
		}
		defer file.Close()
		data, err = io.ReadAll(io.LimitReader(file, proto.MaxCommentFileBytes+1))
		if len(data) > proto.MaxCommentFileBytes {
			return "", nil, errors.New("Update Zoes to open this attachment")
		}
	}
	if data == nil {
		data = []byte{}
	}
	return
}
