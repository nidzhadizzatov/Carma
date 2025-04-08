# 🚗 Car Recommendation Platform

This project is a modular system that generates vehicle recommendations based on user preferences, scrapes user comments from YouTube, classifies them, and stores the data in a Postgres database. It integrates OpenAI's GPT to intelligently suggest vehicles and supplement them with real-world reviews.

---

## 📁 Project Structure

### 1. `/api` — The Recommendation Server

Contains a Go server that:
- Accepts user profiles in the following format: 
   {
      "location": "Denver, CO",
      "financing": true,
      "budget": "400",  // Monthly if financing is true, otherwise total
      "usage": ["commuting", "road trips"],
      "vehicle_condition": "used",  // "new" or "used"
      "must_have_features": ["AWD", "backup camera"],
      "deal_breakers": ["bad gas mileage", "no cruise control"],
      "ownership_duration": "5+ years"
   }
- Calls ChatGPT to generate car recommendations
- Attaches user reviews from the database to each suggestion

### 2. `/scrape` — YouTube Comment Scraper

A Python environment that:
- Downloads YouTube comments using `youtube-comment-downloader`
- Prepares scraped comments for classification

#### 🧪 Getting Started:

cd ./scrape

# (Optional) Create the virtual environment
python -m venv venv

# Activate it
source venv/bin/activate  # On Windows: ./venv/Scripts/activate

# Install dependencies
pip install -r requirements.txt

# Download YouTube comments
youtube-comment-downloader --youtubeid {video_id} --output {output_file}.json

# Format the raw comments
python prepare.py

# Move output to classifier/data/
deactivate  # Exit the virtual environment

##  3. `/classifier`

## 3. `/classifier` – Comment Classifier & Sentiment Scorer

The `/classifier` module processes YouTube comments (previously downloaded via `/scrape`) to determine how **relevant** and **positive** each comment is regarding a specific car make and model.

It uses a **locally running LLM** via [Ollama](https://ollama.com/) and a model like `qwen2.5:4b` to interpret and score each comment.

### 🔍 What It Does

- Loads `.json` files from `./classifier/data/` containing raw YouTube comments.
- For each comment:
  - Extracts the text
  - Sends it to the Ollama model using a structured prompt
  - Receives a JSON response containing:
    - `make` (e.g. `"toyota"`)
    - `model` (e.g. `"rav4"`)
    - `positive` score (float between 0.0 and 1.0)
    - `relevance` score (float between 0.0 and 1.0)
- Appends the scored data to a master list and writes the result to `./classifier/processed/output.json`.

### 🧪 Example Output

{
  "text": "I love my Subaru Outback — it’s been super reliable in the snow.",
  "make": "subaru",
  "model": "outback",
  "positive": 0.93,
  "relevance": 0.88
}
