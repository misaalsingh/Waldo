package main

import (
	"log"
	"os"

	"github.com/vecdb/vecdb/server/auth"
	"github.com/vecdb/vecdb/server/startup"
)

func main() {
	port := os.Getenv("VECDB_PORT")
	if port == "" {
		port = "50051"
	}
	apiKey := os.Getenv("VECDB_OPENAI_API_KEY")

	dataDir := os.Getenv("WALDO_DATA_DIR")
	if dataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal("cannot determine home directory:", err)
		}
		dataDir = home + "/.waldo/data"
	}

	modelsPath := os.Getenv("WALDO_MODELS_PATH")

	cfg := startup.Config{
		Port:       port,
		APIKey:     apiKey,
		DataDir:    dataDir,
		ModelsPath: modelsPath,
	}

	// If launched by waldo, a user store path is provided
	if usersPath := os.Getenv("WALDO_USERS_PATH"); usersPath != "" {
		cfg.UserStore = auth.NewUserStore(usersPath)
	}

	if err := startup.StartServer(cfg); err != nil {
		log.Fatal(err)
	}
}
