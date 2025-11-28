package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	_ "github.com/lib/pq"
	"golang.org/x/sys/windows"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type RequestData struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type Response struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

type Score struct {
	Make      string  `json:"make"`
	Model     string  `json:"model"`
	Positive  float64 `json:"positive"`
	Relevance float64 `json:"relevance"`
}

func checkOllamaRunning() bool {
	client := http.Client{Timeout: 2 * time.Second}
	for i := 0; i < 10; i++ {
		resp, err := client.Get("http://localhost:11434")
		if err == nil && resp.StatusCode == http.StatusOK {
			return true
		}
		log.Printf("Attempt %d: Ollama not running yet - %v\n", i+1, err)
		time.Sleep(2 * time.Second)
	}
	return false
}

func chatWithQwen(prompt string, logger *log.Logger) (*Score, error) {
	url := "http://localhost:11434/api/chat"
	data := RequestData{
		Model: "qwen2.5:0.5b",
		Messages: []Message{
			{
				Role: "system",
				Content: "You're an expert at classifying comments. You will be shown a comment. " +
					"Return only a valid JSON object strictly following the schema below, and nothing else:\n" +
					"{\n  \"make\": \"toyota\",\n  \"model\": \"rav4\",\n  \"positive\": 0.8,\n  \"relevance\": 0.2\n}",
			},
			{Role: "user", Content: prompt},
		},
		Stream: false,
	}
	body, _ := json.Marshal(data)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := ioutil.ReadAll(resp.Body)
		logger.Printf("Non-OK response from chat endpoint: %d\nResponse body: %s\n", resp.StatusCode, string(bodyBytes))
		return nil, fmt.Errorf("chat endpoint returned status %d", resp.StatusCode)
	}

	var result Response
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	var score Score
	if err := json.Unmarshal([]byte(result.Message.Content), &score); err != nil {
		return nil, fmt.Errorf("invalid JSON: %s", result.Message.Content)
	}
	return &score, nil
}

func generateEmbedding(text string, logger *log.Logger) ([]float64, error) {
	url := "http://localhost:11434/api/embeddings"
	payload := map[string]string{
		"model":  "qwen2.5:0.5b",
		"prompt": text,
	}
	body, _ := json.Marshal(payload)

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := ioutil.ReadAll(resp.Body)
		logger.Printf("Non-OK response from embedding endpoint: %d\nResponse body: %s\n", resp.StatusCode, string(bodyBytes))
		return nil, fmt.Errorf("embedding endpoint returned status %d", resp.StatusCode)
	}

	var result struct {
		Embedding []float64 `json:"embedding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	return result.Embedding, nil
}

func main() {

	// Initialize logging
	logFile, err := os.OpenFile("errors.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Printf("Failed to open log file: %v\n", err)
		return
	}
	defer logFile.Close()
	logger := log.New(logFile, "", log.LstdFlags)

	// Start Ollama if not running
	if !checkOllamaRunning() {
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.Command("ollama", "serve")
			cmd.SysProcAttr = &syscall.SysProcAttr{
				HideWindow:    true,
				CreationFlags: windows.CREATE_NO_WINDOW,
			}
		} else {
			cmd = exec.Command("ollama", "serve")
		}
		logger.Println("Starting Ollama...")
		if err := cmd.Start(); err != nil {
			logger.Fatalf("Failed to start Ollama: %v", err)
			return
		}
		defer cmd.Process.Release()

		// Wait for Ollama to start
		if !checkOllamaRunning() {
			logger.Fatal("Ollama failed to start within 20 seconds")
			return
		}
		logger.Println("Ollama started successfully")
	}

	// Process data files
	if err := os.MkdirAll("processed", 0755); err != nil {
		logger.Fatalf("Could not create 'processed' dir: %v\n", err)
	}

	// Create data directory if it doesn't exist
	if err := os.MkdirAll("data", 0755); err != nil {
		logger.Fatalf("Could not create 'data' dir: %v\n", err)
	}

	var allComments []map[string]interface{}
	files, err := ioutil.ReadDir("./data")
	if err != nil {
		logger.Printf("Error reading ./data directory: %v\n", err)
		// Instead of fatal, we'll continue but log the error
		fmt.Println("No data files found in ./data directory - continuing with empty dataset")
	} else {
		logger.Printf("Found %d files in ./data\n", len(files))
	}

	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}

		path := filepath.Join("data", file.Name())
		logger.Printf("Processing file: %s\n", path)
		content, err := ioutil.ReadFile(path)
		if err != nil {
			logger.Printf("Error reading file %s: %v\n", path, err)
			continue
		}

		var comments []map[string]interface{}
		if err := json.Unmarshal(content, &comments); err != nil {
			logger.Printf("Error parsing JSON in %s: %v\n", path, err)
			continue
		}

		for i, comment := range comments {
			text, ok := comment["text"].(string)
			if !ok {
				logger.Printf("Missing 'text' field in %s (index %d)\n", path, i)
				continue
			}

			score, err := chatWithQwen(text, logger)
			if err != nil {
				logger.Printf("Classification error in %s: %v\n", path, err)
				continue
			}

			embedding, err := generateEmbedding(text, logger)
			if err != nil {
				logger.Printf("Embedding error in %s: %v\n", path, err)
				continue
			}

			comment["make"] = score.Make
			comment["model"] = score.Model
			comment["positive"] = score.Positive
			comment["relevance"] = score.Relevance
			comment["embedding"] = embedding

			allComments = append(allComments, comment)
		}
	}

	// Save output.json
	outPath := filepath.Join("processed", "output.json")
	logger.Printf("Writing output to %s\n", outPath)
	jsonOut, err := json.MarshalIndent(allComments, "", "  ")
	if err != nil {
		logger.Fatalf("Error marshaling JSON: %v\n", err)
		return
	}
	if err := ioutil.WriteFile(outPath, jsonOut, 0644); err != nil {
		logger.Fatalf("Error writing output: %v\n", err)
		return
	}
	logger.Println("✅ JSON written to processed/output.json")

	// Write SQL insert statements
	sqlPath := "queries.sql"
	logger.Printf("Writing SQL to %s\n", sqlPath)
	sqlFile, err := os.Create(sqlPath)
	if err != nil {
		logger.Fatalf("Failed to create queries.sql: %v\n", err)
		return
	}
	defer sqlFile.Close()

	for _, c := range allComments {
		text, ok := c["text"].(string)
		if !ok {
			logger.Println("Warning: 'text' field missing in comment")
			continue
		}
		text = strings.ReplaceAll(text, "'", "''")

		make, ok := c["make"].(string)
		if !ok {
			logger.Println("Warning: 'make' field missing in comment")
			continue
		}

		model, ok := c["model"].(string)
		if !ok {
			logger.Println("Warning: 'model' field missing in comment")
			continue
		}

		positive, ok := c["positive"].(float64)
		if !ok {
			logger.Println("Warning: 'positive' field missing in comment")
			continue
		}

		relevance, ok := c["relevance"].(float64)
		if !ok {
			logger.Println("Warning: 'relevance' field missing in comment")
			continue
		}

		embedding, ok := c["embedding"].([]float64)
		if !ok {
			logger.Println("Warning: 'embedding' field missing in comment")
			continue
		}

		// Format embedding array for pgvector
		var embedStr strings.Builder
		embedStr.WriteString("[")
		for i, v := range embedding {
			if i > 0 {
				embedStr.WriteString(",")
			}
			embedStr.WriteString(fmt.Sprintf("%f", v))
		}
		embedStr.WriteString("]")

		query := fmt.Sprintf(
			"INSERT INTO reviews (text, make, model, positive, relevance, embedding) VALUES ('%s', '%s', '%s', %.4f, %.4f, '%s'::vector);\n",
			text, make, model, positive, relevance, embedStr.String(),
		)

		if _, err := sqlFile.WriteString(query); err != nil {
			logger.Printf("Error writing SQL query: %v\n", err)
			continue
		}
	}

	logger.Println("✅ SQL written to queries.sql")
	fmt.Println("✅ SQL written to queries.sql")
}
