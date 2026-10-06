package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/vecdb/vecdb/server/auth"
	"golang.org/x/term"
)

func usersPath() string {
	return filepath.Join(waldoDir(), "users.yaml")
}

func runUserCreate(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo user create <username>")
		os.Exit(1)
	}
	username := args[0]

	fmt.Printf("Password for %s: ", username)
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error reading password: %v\n", err)
		os.Exit(1)
	}
	if len(password) == 0 {
		fmt.Fprintln(os.Stderr, "Error: password cannot be empty")
		os.Exit(1)
	}

	store := auth.NewUserStore(usersPath())
	if err := store.CreateUser(username, string(password)); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("User %q created.\n", username)
}

func runUserDelete(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo user delete <username>")
		os.Exit(1)
	}
	username := args[0]
	store := auth.NewUserStore(usersPath())
	if err := store.DeleteUser(username); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("User %q deleted.\n", username)
}

func runUserList() {
	store := auth.NewUserStore(usersPath())
	users, err := store.ListUsers()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if len(users) == 0 {
		fmt.Println("No users configured. Use 'waldo user create <username>'.")
		return
	}
	for _, u := range users {
		fmt.Println(u)
	}
}

func runUser(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo user <create|delete|list> [args...]")
		os.Exit(1)
	}
	switch args[0] {
	case "create":
		runUserCreate(args[1:])
	case "delete":
		runUserDelete(args[1:])
	case "list":
		runUserList()
	default:
		fmt.Fprintf(os.Stderr, "Unknown user command: %s\nUsage: waldo user <create|delete|list>\n", args[0])
		os.Exit(1)
	}
}
