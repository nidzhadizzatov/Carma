package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
	openai "github.com/sashabaranov/go-openai"
)

type Review struct {
	ID     string `json:"id"`
	Make   string `json:"make"`
	Model  string `json:"model"`
	Year   int    `json:"year"`
	Review string `json:"review"`
}

func findReviews(makeStr string, modelStr string, year int) ([]Review, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	// If DATABASE_URL is empty or does not start with "postgres://", build it from individual env variables.
	if databaseURL == "" || !strings.HasPrefix(databaseURL, "postgres://") {
		user := os.Getenv("POSTGRES_USER")
		pass := os.Getenv("POSTGRES_PASSWORD")
		db := os.Getenv("POSTGRES_DB")
		databaseURL = fmt.Sprintf("postgres://%s:%s@localhost:5432/%s", user, pass, db)
	}

	conn, err := pgx.Connect(context.Background(), databaseURL)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to database: %w", err)
	}
	defer conn.Close(context.Background())

	query := `SELECT id, make, model, year, review FROM reviews WHERE make = $1 AND model = $2`
	rows, err := conn.Query(context.Background(), query, makeStr, modelStr)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	var results []Review
	for rows.Next() {
		var r Review
		err := rows.Scan(&r.ID, &r.Make, &r.Model, &r.Year, &r.Review)
		if err != nil {
			return nil, fmt.Errorf("row scan failed: %w", err)
		}
		results = append(results, r)
	}

	fmt.Printf("Found %d reviews for %s %s\n", len(results), makeStr, modelStr)

	return results, nil
}

type Profile struct {
	Location          string   `json:"location"`
	Financing         bool     `json:"financing"`
	Budget            string   `json:"budget"`
	Usage             []string `json:"usage"`
	VehicleCondition  string   `json:"vehicle_condition"`
	MustHaveFeatures  []string `json:"must_have_features"`
	DealBreakers      []string `json:"deal_breakers"`
	OwnershipDuration string   `json:"ownership_duration"`
}

// Recommendation structure as expected from ChatGPT
type Recommendation struct {
	Make   string   `json:"make"`
	Model  string   `json:"model"`
	Year   []int    `json:"year"`
	Reason string   `json:"reason"`
	Pros   []string `json:"pros"`
	Cons   []string `json:"cons"`
	// Additional property to include user reviews.
	UserReviews []Review `json:"user_reviews,omitempty"`
}

type RecommendationsResponse struct {
	Recommendations []Recommendation `json:"recommendations"`
}

func main() {

	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}

	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		log.Fatal("OPENAI_API_KEY is not set")
	}

	client := openai.NewClient(apiKey)
	router := gin.Default()

	router.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, "Healthy")
	})

	router.OPTIONS("/generate", func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type,Authorization")
		c.Status(http.StatusOK)
	})

	// Modified handler to generate validated recommendations with user reviews
	router.POST("/generate", func(c *gin.Context) {
		var profile Profile
		if err := c.BindJSON(&profile); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid JSON"})
			return
		}

		recResp, err := getRecommendationsWithReviews(client, profile)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.Header("Access-Control-Allow-Origin", "*")
		c.JSON(http.StatusOK, recResp)
	})

	router.Run(":8080")
}

// getRecommendationsWithReviews validates the ChatGPT output and adds user reviews.
func getRecommendationsWithReviews(client *openai.Client, profile Profile) (RecommendationsResponse, error) {
	var recommendationsResponse RecommendationsResponse

	maxTriesStr := os.Getenv("MAX_GENERATION_TRIES")
	maxTries, err := strconv.Atoi(maxTriesStr)
	if err != nil || maxTries <= 0 {
		maxTries = 3 // default if MAX_GENERATION_TRIES is not set or invalid
	}

	// Loop to regenerate recommendations until valid JSON is produced
	for i := 0; i < maxTries; i++ {
		response, err := generateRecommendation(client, profile)
		if err != nil {
			return recommendationsResponse, fmt.Errorf("failed to generate recommendation: %w", err)
		}

		err = json.Unmarshal([]byte(response), &recommendationsResponse)
		if err == nil && len(recommendationsResponse.Recommendations) > 0 {
			// Valid JSON and at least one recommendation found
			break
		}
		if i == maxTries-1 {
			return recommendationsResponse, fmt.Errorf("unable to generate valid recommendation after %d attempts", maxTries)
		}
	}

	// For each recommendation, query the database to attach user reviews.
	for index, rec := range recommendationsResponse.Recommendations {
		var year int
		if len(rec.Year) > 0 {
			year = rec.Year[0] // use the first year as an example; the query ignores year anyway.
		}
		reviews, err := findReviews(rec.Make, rec.Model, year)
		if err != nil {
			// Log error and continue with an empty slice of reviews if DB query fails.
			log.Printf("error fetching reviews for %s %s: %v", rec.Make, rec.Model, err)
			reviews = []Review{}
		}
		recommendationsResponse.Recommendations[index].UserReviews = reviews
	}

	return recommendationsResponse, nil
}

// generateRecommendation calls the OpenAI API to generate a recommendation.
func generateRecommendation(client *openai.Client, profile Profile) (string, error) {
	prompt := buildPrompt(profile)

	resp, err := client.CreateChatCompletion(
		context.Background(),
		openai.ChatCompletionRequest{
			Model: openai.GPT3Dot5Turbo,
			Messages: []openai.ChatCompletionMessage{
				{
					Role: "system",
					Content: `You are a knowledgeable vehicle advisor who helps users find the best car based on their lifestyle, preferences, and needs.
					You provide thoughtful, unbiased recommendations without trying to persuade or sell.
					Be clear, concise, and practical in your suggestions.
					Consider factors like location, usage, budget, condition preferences, must-have features, and deal breakers.
					Explain your reasoning in a friendly and informative tone, as if you're helping a friend make a smart decision.

					Your response must follow this exact JSON structure:

					{
					"recommendations": [
						{
							"make": "string",         // The car manufacturer, lowercase (e.g., "toyota")
							"model": "string",        // The specific model recommended, lowercase (e.g., "rav4")
							"year": [number, number], // Recommended year range, where year[0] is the start and year[1] is the end.
							"reason": "string",       // A brief explanation of why this vehicle is a good match for the user's needs.
							"pros": ["string"],       // Key strengths or advantages of this vehicle.
							"cons": ["string"]        // Notable downsides or trade-offs of this vehicle.
						}
					]
					}

					Be specific and fact-based in your recommendation. Take into account the user's location, driving needs, budget, and preferred vehicle condition.
					Include at least 2 recommendations, but no more than 5.
					Do not include any text outside the JSON object.`,
				},
				{
					Role:    "user",
					Content: prompt,
				},
			},
		},
	)

	if err != nil {
		return "", err
	}

	return resp.Choices[0].Message.Content, nil
}

func buildPrompt(profile Profile) string {
	financing := "I plan to buy the vehicle outright, without using credit."
	if profile.Financing {
		financing = "I am considering financing options for the vehicle."
	}

	budget := fmt.Sprintf("My total budget is %s.", profile.Budget)
	if profile.Financing {
		budget = fmt.Sprintf("I expect to pay up to $%s per month.", profile.Budget)
	}

	return fmt.Sprintf(`I am planning to buy a vehicle and I live in %s. 
	Please take into account the geographical features and traffic conditions of the area, as well as the cost of maintaining a vehicle. 
	%s
	%s
	I primarily plan to use the vehicle for %s, and I prefer %s vehicles. 
	The vehicle must have the following features: %s.
	I would like to avoid vehicles with the following characteristics: %s.
	I intend to own the vehicle for %s.`,
		profile.Location,
		financing,
		budget,
		strings.Join(profile.Usage, ", "),
		profile.VehicleCondition,
		strings.Join(profile.MustHaveFeatures, ", "),
		strings.Join(profile.DealBreakers, ", "),
		profile.OwnershipDuration,
	)
}
