package db_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sqlc-dev/sqlc-gen-go/examples/pgx/db"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func setupTestDB(t *testing.T) (*pgxpool.Pool, func()) {
	t.Helper()

	ctx := context.Background()

	pgContainer, err := postgres.Run(ctx,
		"postgres:18-alpine",
		postgres.WithDatabase("testdb"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("failed to start postgres container: %v", err)
	}

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("failed to get connection string: %v", err)
	}

	var pool *pgxpool.Pool
	for range 10 {
		pool, err = pgxpool.New(ctx, connStr)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				break
			}
			pool.Close()
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatalf("failed to connect to database after retries: %v", err)
	}

	// Create schema
	schema := `
DROP TYPE IF EXISTS user_status CASCADE;
CREATE TYPE user_status AS ENUM ('active', 'inactive', 'banned');

DROP TABLE IF EXISTS posts;
DROP TABLE IF EXISTS users;
CREATE TABLE users (
  id BIGSERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE,
  status user_status NOT NULL DEFAULT 'active',
  description TEXT DEFAULT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE posts (
  id         BIGSERIAL PRIMARY KEY,
  author_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  title      TEXT NOT NULL,
  body       TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
`
	if _, err := pool.Exec(ctx, schema); err != nil {
		t.Fatalf("failed to create schema: %v", err)
	}

	cleanup := func() {
		pool.Close()
		if err := pgContainer.Terminate(ctx); err != nil {
			t.Logf("failed to terminate container: %v", err)
		}
	}

	return pool, cleanup
}

func TestQueries(t *testing.T) {
	ctx := context.Background()
	pool, cleanup := setupTestDB(t)
	defer cleanup()

	d := db.New(db.NewExecutor(pool))

	// Test CreateUser (:one with RETURNING)
	t.Run("CreateUser", func(t *testing.T) {
		user, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "foobar",
			Email:  "foobar@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		if user.Name != "foobar" {
			t.Errorf("expected name foobar, got %s", user.Name)
		}
		if user.Email != "foobar@example.com" {
			t.Errorf("expected email foobar@example.com, got %s", user.Email)
		}
		if user.ID == 0 {
			t.Error("expected non-zero ID")
		}
	})

	// Test GetUser (:one)
	t.Run("GetUser", func(t *testing.T) {
		created, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "foobaz",
			Email:  "foobaz@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		user, err := d.Run(ctx, db.GetUser(created.ID))
		if err != nil {
			t.Fatalf("GetUser failed: %v", err)
		}
		if user.Name != "foobaz" {
			t.Errorf("expected name foobaz, got %s", user.Name)
		}
	})

	// Test ListUsers (:many)
	t.Run("ListUsers", func(t *testing.T) {
		users, err := d.Run(ctx, db.ListUsers())
		if err != nil {
			t.Fatalf("ListUsers failed: %v", err)
		}
		if len(users) < 2 {
			t.Errorf("expected at least 2 users, got %d", len(users))
		}
	})

	// Test UpdateUserEmail (:execrows)
	t.Run("UpdateUserEmail", func(t *testing.T) {
		created, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "barbaz",
			Email:  "barbaz@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		rows, err := d.Run(ctx, db.UpdateUserEmail(created.ID, "barbaz.updated@example.com"))
		if err != nil {
			t.Fatalf("UpdateUserEmail failed: %v", err)
		}
		if rows != 1 {
			t.Errorf("expected 1 row updated, got %d", rows)
		}

		user, err := d.Run(ctx, db.GetUser(created.ID))
		if err != nil {
			t.Fatalf("GetUser failed: %v", err)
		}
		if user.Email != "barbaz.updated@example.com" {
			t.Errorf("expected email barbaz.updated@example.com, got %s", user.Email)
		}
	})

	// Test GetUserForUpdate (:one with FOR UPDATE)
	t.Run("GetUserForUpdate", func(t *testing.T) {
		created, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "barfoo",
			Email:  "barfoo@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		user, err := d.Run(ctx, db.GetUserForUpdate(created.ID))
		if err != nil {
			t.Fatalf("GetUserForUpdate failed: %v", err)
		}
		if user.Name != "barfoo" {
			t.Errorf("expected name barfoo, got %s", user.Name)
		}
	})

	// Test DeleteUser (:exec)
	t.Run("DeleteUser", func(t *testing.T) {
		created, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "bazbar",
			Email:  "bazbar@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		_, err = d.Run(ctx, db.DeleteUser(created.ID))
		if err != nil {
			t.Fatalf("DeleteUser failed: %v", err)
		}

		_, err = d.Run(ctx, db.GetUser(created.ID))
		if err == nil {
			t.Error("expected error for deleted user, got nil")
		}
	})

	// Test BatchInsertUsers (:batchexec)
	t.Run("BatchInsertUsers", func(t *testing.T) {
		params := []db.BatchInsertUsersParams{
			{Name: "batch1", Email: "batch1@example.com"},
			{Name: "batch2", Email: "batch2@example.com"},
			{Name: "batch3", Email: "batch3@example.com"},
		}

		results, err := d.Run(ctx, db.BatchInsertUsers(params))
		if err != nil {
			t.Fatalf("BatchInsertUsers failed: %v", err)
		}
		defer results.Close()

		count := 0
		results.Exec(func(i int, err error) {
			if err != nil {
				t.Errorf("batch item %d failed: %v", i, err)
			}
			count++
		})
		if count != 3 {
			t.Errorf("expected 3 batch executions, got %d", count)
		}
	})

	// Test BatchGetUsers (:batchone)
	t.Run("BatchGetUsers", func(t *testing.T) {
		// First create some users to get
		user1, _ := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name: "batchget1", Email: "batchget1@example.com",
			Status: db.UserStatusActive,
		}))
		user2, _ := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name: "batchget2", Email: "batchget2@example.com",
			Status: db.UserStatusActive,
		}))

		ids := []int64{user1.ID, user2.ID}

		results, err := d.Run(ctx, db.BatchGetUsers(ids))
		if err != nil {
			t.Fatalf("BatchGetUsers failed: %v", err)
		}
		defer results.Close()

		count := 0
		results.QueryRow(func(i int, user db.User, err error) {
			if err != nil {
				t.Errorf("batch item %d failed: %v", i, err)
			}
			count++
		})
		if count != 2 {
			t.Errorf("expected 2 batch results, got %d", count)
		}
	})

	// Test BatchListUsersByEmail (:batchmany)
	t.Run("BatchListUsersByEmail", func(t *testing.T) {
		emails := []string{"batch%", "foobar%"}

		results, err := d.Run(ctx, db.BatchListUsersByEmail(emails))
		if err != nil {
			t.Fatalf("BatchListUsersByEmail failed: %v", err)
		}
		defer results.Close()

		count := 0
		results.Query(func(i int, users []db.User, err error) {
			if err != nil {
				t.Errorf("batch item %d failed: %v", i, err)
			}
			count++
		})
		if count != 2 {
			t.Errorf("expected 2 batch results, got %d", count)
		}
	})

	// Test BulkInsertUsers (:copyfrom)
	t.Run("BulkInsertUsers", func(t *testing.T) {
		rows := []db.BulkInsertUsersParams{
			{Name: "bulk1", Email: "bulk1@example.com"},
			{Name: "bulk2", Email: "bulk2@example.com"},
			{Name: "bulk3", Email: "bulk3@example.com"},
		}

		count, err := d.Run(ctx, db.BulkInsertUsers(rows))
		if err != nil {
			t.Fatalf("BulkInsertUsers failed: %v", err)
		}
		if count != 3 {
			t.Errorf("expected 3 rows inserted, got %d", count)
		}
	})

	t.Run("WrapErrors", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		check := func(name string, err error) {
			t.Helper()
			if !errors.Is(err, context.Canceled) {
				t.Errorf("%s: expected context.Canceled, got %v", name, err)
			} else if !strings.HasPrefix(err.Error(), "query "+name+": ") {
				t.Errorf("%s: unexpected error message %q", name, err)
			}
		}

		_, err := d.Run(canceled, db.GetUser(1))
		check("GetUser", err)
		_, err = d.Run(canceled, db.ListUsers())
		check("ListUsers", err)
		_, err = d.Run(canceled, db.DeleteUser(1))
		check("DeleteUser", err)
		_, err = d.Run(canceled, db.UpdateUserEmail(1, "a@example.com"))
		check("UpdateUserEmail", err)
		_, err = d.Run(canceled, db.BulkInsertUsers(nil))
		check("BulkInsertUsers", err)
	})

	// Test WithTx - successful transaction
	t.Run("WithTx_Success", func(t *testing.T) {
		var createdID int64

		err := d.WithTx(ctx, func(tx db.DB) error {
			// Create a user in transaction
			user, err := tx.Run(ctx, db.CreateUser(db.CreateUserParams{
				Name:   "tx_user",
				Email:  "tx_user@example.com",
				Status: db.UserStatusActive,
			}))
			if err != nil {
				return err
			}
			createdID = user.ID

			// Update the user's email in the same transaction
			_, err = tx.Run(ctx, db.UpdateUserEmail(user.ID, "tx_user_updated@example.com"))
			return err
		})
		if err != nil {
			t.Fatalf("WithTx failed: %v", err)
		}

		// Verify the transaction was committed
		user, err := d.Run(ctx, db.GetUser(createdID))
		if err != nil {
			t.Fatalf("GetUser after transaction failed: %v", err)
		}
		if user.Email != "tx_user_updated@example.com" {
			t.Errorf("expected email tx_user_updated@example.com, got %s", user.Email)
		}
	})

	// Test WithTx - rollback on panic
	t.Run("WithTx_Panic", func(t *testing.T) {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("expected panic to propagate")
				}
			}()
			_ = d.WithTx(ctx, func(db.DB) error { panic("boom") })
		}()

		if n := pool.Stat().AcquiredConns(); n != 0 {
			t.Errorf("expected no connections in use, got %d", n)
		}
	})

	// Test WithTx - rollback on error
	t.Run("WithTx_Rollback", func(t *testing.T) {
		var createdID int64

		err := d.WithTx(ctx, func(tx db.DB) error {
			// Create a user in transaction
			user, err := tx.Run(ctx, db.CreateUser(db.CreateUserParams{
				Name:   "tx_rollback",
				Email:  "tx_rollback@example.com",
				Status: db.UserStatusActive,
			}))
			if err != nil {
				return err
			}
			createdID = user.ID

			// Return an error to trigger rollback
			return context.Canceled
		})

		if err == nil {
			t.Fatal("expected error from WithTx, got nil")
		}

		// Verify the transaction was rolled back - user should not exist
		_, err = d.Run(ctx, db.GetUser(createdID))
		if err == nil {
			t.Error("expected error for rolled back user creation, got nil")
		}
	})

	// Test WithTx - nested queries
	t.Run("WithTx_NestedQueries", func(t *testing.T) {
		err := d.WithTx(ctx, func(tx db.DB) error {
			// Create multiple users in a transaction
			user1, err := tx.Run(ctx, db.CreateUser(db.CreateUserParams{
				Name:   "tx_batch1",
				Email:  "tx_batch1@example.com",
				Status: db.UserStatusActive,
			}))
			if err != nil {
				return err
			}

			user2, err := tx.Run(ctx, db.CreateUser(db.CreateUserParams{
				Name:   "tx_batch2",
				Email:  "tx_batch2@example.com",
				Status: db.UserStatusActive,
			}))
			if err != nil {
				return err
			}

			// Verify we can read them within the transaction
			retrieved, err := tx.Run(ctx, db.GetUser(user1.ID))
			if err != nil {
				return err
			}
			if retrieved.Name != "tx_batch1" {
				t.Errorf("expected name tx_batch1, got %s", retrieved.Name)
			}

			// Update one of them
			_, err = tx.Run(ctx, db.UpdateUserEmail(user2.ID, "tx_batch2_modified@example.com"))
			return err
		})
		if err != nil {
			t.Fatalf("WithTx nested queries failed: %v", err)
		}
	})

	// sqlc.embed: row hydrates two struct fields, one per embedded table.
	t.Run("GetPostWithAuthor", func(t *testing.T) {
		author, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "embed_author",
			Email:  "embed_author@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}

		post, err := d.Run(ctx, db.CreatePost(db.CreatePostParams{
			AuthorID: author.ID,
			Title:    "embed_title",
			Body:     "embed_body",
		}))
		if err != nil {
			t.Fatalf("CreatePost failed: %v", err)
		}

		row, err := d.Run(ctx, db.GetPostWithAuthor(post.ID))
		if err != nil {
			t.Fatalf("GetPostWithAuthor failed: %v", err)
		}
		if row.Post.ID != post.ID || row.Post.Title != "embed_title" || row.Post.Body != "embed_body" {
			t.Errorf("post not hydrated: %+v", row.Post)
		}
		if row.User.ID != author.ID || row.User.Name != "embed_author" || row.User.Email != "embed_author@example.com" {
			t.Errorf("embedded user not hydrated: %+v", row.User)
		}
	})

	t.Run("ListPostsWithAuthor", func(t *testing.T) {
		author, err := d.Run(ctx, db.CreateUser(db.CreateUserParams{
			Name:   "embed_lister",
			Email:  "embed_lister@example.com",
			Status: db.UserStatusActive,
		}))
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		for i, title := range []string{"a", "b"} {
			if _, err := d.Run(ctx, db.CreatePost(db.CreatePostParams{
				AuthorID: author.ID,
				Title:    title,
				Body:     "body",
			})); err != nil {
				t.Fatalf("CreatePost #%d failed: %v", i, err)
			}
		}

		rows, err := d.Run(ctx, db.ListPostsWithAuthor())
		if err != nil {
			t.Fatalf("ListPostsWithAuthor failed: %v", err)
		}
		if len(rows) < 2 {
			t.Fatalf("expected at least 2 rows, got %d", len(rows))
		}
		for _, row := range rows {
			if row.Post.ID == 0 || row.Post.Title == "" {
				t.Errorf("post not hydrated: %+v", row.Post)
			}
			if row.User.ID == 0 || row.User.Name == "" || row.User.Email == "" {
				t.Errorf("embedded user not hydrated: %+v", row.User)
			}
			if row.Post.AuthorID != row.User.ID {
				t.Errorf("author_id %d does not match embedded user.id %d", row.Post.AuthorID, row.User.ID)
			}
		}
	})
}
