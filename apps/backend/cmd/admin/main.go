package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/joho/godotenv"
	"golang.org/x/term"

	"aprol/backend/internal/auth"
	"aprol/backend/internal/database"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}

	log.Print("Администратор создан")
}

func run() error {
	if len(os.Args) != 2 || strings.TrimSpace(os.Args[1]) == "" || len(os.Args[1]) > 128 {
		return errors.New("usage: go run ./cmd/admin <username>")
	}

	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot load .env")
	}

	ctx := context.Background()

	pool, err := database.Open(ctx)
	if err != nil {
		return err
	}

	if pool == nil {
		return errors.New("run make db-up and make migrate")
	}
	defer pool.Close()

	password, err := readPassword("Пароль (от 15 символов): ")
	if err != nil {
		return err
	}
	defer clear(password)

	if utf8.RuneCount(password) < 15 || len(password) > 256 {
		return errors.New("минимум 15 символов, максимум 256 байт")
	}

	repeat, err := readPassword("Повторите пароль: ")
	if err != nil {
		return err
	}
	defer clear(repeat)

	if !bytes.Equal(password, repeat) {
		return errors.New("пароли не совпадают")
	}

	store := auth.Store{DB: pool}

	return store.CreateAdmin(ctx, strings.TrimSpace(os.Args[1]), password)
}

func readPassword(prompt string) ([]byte, error) {
	fmt.Print(prompt)

	password, err := term.ReadPassword(int(os.Stdin.Fd()))

	fmt.Println()

	return password, err
}
