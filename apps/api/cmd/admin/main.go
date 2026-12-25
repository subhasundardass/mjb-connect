package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"github.com/mjb-group/mjb-connect/internal/platform/database"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "create" {
		fmt.Fprintln(os.Stderr, "Usage: go run ./cmd/admin create")
		os.Exit(1)
	}

	if err := createAdmin(); err != nil {
		fmt.Fprintln(os.Stderr, "Admin creation failed:", err)
		os.Exit(1)
	}
}

func createAdmin() error {
	_ = godotenv.Load()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	reader := bufio.NewReader(os.Stdin)

	name, err := readLine(reader, "Administrator name: ")
	if err != nil {
		return err
	}
	if name == "" {
		return errors.New("name is required")
	}

	email, err := readLine(reader, "Administrator email: ")
	if err != nil {
		return err
	}
	email = strings.ToLower(strings.TrimSpace(email))

	if !strings.Contains(email, "@") || strings.ContainsAny(email, " \t\r\n") {
		return errors.New("enter a valid email address")
	}

	password, err := readPassword("Password (minimum 7 characters): ")
	if err != nil {
		return err
	}
	if len(password) < 7 {
		return errors.New("password must contain at least 7 bytes")
	}

	confirmation, err := readPassword("Confirm password: ")
	if err != nil {
		return err
	}
	if password != confirmation {
		return errors.New("passwords do not match")
	}

	hash, err := bcrypt.GenerateFromPassword(
		[]byte(password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := database.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var organizationID int64

	err = tx.QueryRow(ctx, `
		SELECT id
		FROM organizations
		WHERE slug = 'mjb-group'
		  AND status = 'active'
	`).Scan(&organizationID)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("active MJB Group organization not found; apply initial data migration first")
		}
		return err
	}

	var existing bool

	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM users
			WHERE organization_id = $1
			  AND LOWER(email) = $2
		)
	`, organizationID, email).Scan(&existing)

	if err != nil {
		return err
	}
	if existing {
		return errors.New("a user with this email already exists in MJB Group")
	}

	var roleID int64

	err = tx.QueryRow(ctx, `
		SELECT id
		FROM roles
		WHERE organization_id = $1
		  AND LOWER(name) = 'admin'
	`, organizationID).Scan(&roleID)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("Admin role not found; apply initial data migration first")
		}
		return err
	}

	var userID int64

	err = tx.QueryRow(ctx, `
		INSERT INTO users (
			organization_id,
			name,
			email,
			password_hash,
			status
		)
		VALUES ($1, $2, $3, $4, 'active')
		RETURNING id
	`, organizationID, name, email, string(hash)).Scan(&userID)

	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO user_roles (user_id, role_id)
		VALUES ($1, $2)
	`, userID, roleID)

	if err != nil {
		return fmt.Errorf("assign Admin role: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO audit_logs (
			organization_id,
			actor_user_id,
			action,
			entity_type,
			entity_id,
			details
		)
		VALUES ($1, $2, 'user.created', 'user', $3,
		        '{"source":"cli","role":"Admin"}'::jsonb)
	`, organizationID, userID, fmt.Sprint(userID))

	if err != nil {
		return fmt.Errorf("create audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit admin creation: %w", err)
	}

	fmt.Println()
	fmt.Println("Administrator created successfully.")
	fmt.Println("User ID:", userID)
	fmt.Println("Name:", name)
	fmt.Println("Email:", email)
	fmt.Println("Role: Admin")

	return nil
}

func readLine(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	value, err := reader.ReadString('\n')
	if err != nil && len(value) == 0 {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

func readPassword(prompt string) (string, error) {
	fmt.Print(prompt)

	password, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Println()

	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}

	return string(password), nil
}
