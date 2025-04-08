package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Message and RequestData define the payload for the Ollama API.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type RequestData struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

// Response is the structure we expect from Ollama.
type Response struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

// Score holds the fields returned by Ollama.
type Score struct {
	Make      string  `json:"make"`
	Model     string  `json:"model"`
	Positive  float64 `json:"positive"`
	Relevance float64 `json:"relevance"`
}

// checkOllamaRunning checks if the Ollama service is running.
func checkOllamaRunning() bool {
	// Using pgrep with a case-insensitive search.
	cmd := exec.Command("pgrep", "-i", "ollama")
	err := cmd.Run()
	return err == nil
}

// chatWithDeepseek sends a comment (prompt) to Ollama and returns the parsed Score.
func chatWithDeepseek(prompt string) (*Score, error) {
	url := "http://localhost:11434/api/chat"
	headers := map[string]string{
		"Content-Type": "application/json",
	}

	data := RequestData{
		Model: "qwen2.5:4b",
		Messages: []Message{
			{
				Role: "system",
				Content: "You're an expert at classifying comments. You will be shown a comment. " +
					"Return only a valid JSON object strictly following the schema below, and nothing else:\n" +
					"{\n  \"make\": \"toyota\",\n  \"model\": \"rav4\",\n  \"positive\": 0.8,\n  \"relevance\": 0.2\n}",
			},
			{
				Role:    "user",
				Content: prompt,
			},
		},
		Stream: false,
	}

	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request data: %w", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}

	for key, value := range headers {
		req.Header.Add(key, value)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read HTTP response: %w", err)
	}

	var respData Response
	if err := json.Unmarshal(body, &respData); err != nil {
		return nil, fmt.Errorf("failed to parse outer response JSON: %w, raw: %s", err, string(body))
	}

	var score Score
	if err := json.Unmarshal([]byte(respData.Message.Content), &score); err != nil {
		return nil, fmt.Errorf("failed to parse score JSON: %w, raw: %s", err, respData.Message.Content)
	}

	return &score, nil
}

func main() {
	// Open the log file for errors.
	logFile, err := os.OpenFile("errors.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Printf("Failed to open log file: %v\n", err)
		return
	}
	defer logFile.Close()
	logger := log.New(logFile, "", log.LstdFlags)

	// Check if Ollama is running; if not, start it.
	if !checkOllamaRunning() {
		fmt.Println("❌ Ollama service is not running. Starting it now...")
		cmd := exec.Command("ollama", "serve", "--model", "deepseek-coder")
		if err := cmd.Start(); err != nil {
			logger.Fatalf("Failed to start Ollama: %v\n", err)
			return
		}
		// Wait a few seconds to allow Ollama to initialize.
		time.Sleep(5 * time.Second)
	}

	// Create the processed directory if it doesn't exist.
	if err := os.MkdirAll("processed", 0755); err != nil {
		logger.Fatalf("Failed to create processed directory: %v\n", err)
	}

	// Accumulate all processed comments in this slice.
	var allComments []map[string]interface{}

	// List all JSON files in the ./data directory.
	files, err := ioutil.ReadDir("./data")
	if err != nil {
		logger.Fatalf("Error reading directory ./data: %v\n", err)
		return
	}

	// Process each JSON file.
	for _, fileInfo := range files {
		if fileInfo.IsDir() || filepath.Ext(fileInfo.Name()) != ".json" {
			continue
		}

		filePath := filepath.Join("data", fileInfo.Name())
		fmt.Printf("Processing file: %s\n", filePath)

		content, err := ioutil.ReadFile(filePath)
		if err != nil {
			logger.Printf("Error reading file %s: %v\n", filePath, err)
			continue
		}

		var comments []map[string]interface{}
		if err := json.Unmarshal(content, &comments); err != nil {
			logger.Printf("Error decoding JSON from file %s: %v\n", filePath, err)
			continue
		}

		for i, comment := range comments {
			text, ok := comment["text"].(string)
			if !ok {
				logger.Printf("File %s: Comment at index %d does not have a valid 'text' field\n", filePath, i)
				continue
			}

			fmt.Printf("🗨️ Processing comment: %s\n", text)
			score, err := chatWithDeepseek(text)
			if err != nil {
				logger.Printf("File %s: Error processing comment at index %d: %v\n", filePath, i, err)
				continue
			}

			// Add the scores to the comment.
			comment["positive"] = score.Positive
			comment["relevance"] = score.Relevance

			// Append this processed comment to the overall slice.
			allComments = append(allComments, comment)
		}
	}

	// Write all processed comments to a single output file.
	outputPath := filepath.Join("processed", "output.json")
	newData, err := json.MarshalIndent(allComments, "", "  ")
	if err != nil {
		logger.Fatalf("Error marshaling combined JSON: %v\n", err)
		return
	}
	if err := ioutil.WriteFile(outputPath, newData, 0644); err != nil {
		logger.Fatalf("Error writing output file %s: %v\n", outputPath, err)
		return
	}

	fmt.Printf("✅ Processed data written to %s\n", outputPath)
}
