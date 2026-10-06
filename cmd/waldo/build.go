package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func runBuild() {
	// Find project root by looking for CMakeLists.txt
	root, err := findProjectRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	buildDir := filepath.Join(root, "build")
	if _, err := os.Stat(buildDir); os.IsNotExist(err) {
		fmt.Println("Build directory not found. Running cmake configure first...")
		configure := exec.Command("cmake", "-B", "build", "-S", ".")
		configure.Dir = root
		configure.Stdout = os.Stdout
		configure.Stderr = os.Stderr
		if err := configure.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "cmake configure failed: %v\n", err)
			os.Exit(1)
		}
	}

	fmt.Println("Building C++ engine...")
	cmd := exec.Command("cmake", "--build", "build")
	cmd.Dir = root
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Build failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Build complete.")
}

func findProjectRoot() (string, error) {
	// Try current directory first
	if _, err := os.Stat("CMakeLists.txt"); err == nil {
		abs, _ := filepath.Abs(".")
		return abs, nil
	}
	// Try finding it relative to the waldo binary
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(dir, "CMakeLists.txt")); err == nil {
			return dir, nil
		}
		// One level up (if binary is in project root or a subdir)
		parent := filepath.Dir(dir)
		if _, err := os.Stat(filepath.Join(parent, "CMakeLists.txt")); err == nil {
			return parent, nil
		}
	}
	return "", fmt.Errorf("cannot find project root (no CMakeLists.txt). Run from the VecDB directory.")
}
