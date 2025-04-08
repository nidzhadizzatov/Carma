#!/usr/bin/env python3

import os
import json
import questionary

def main():
   # 1. List all JSON files in the current directory
   json_files = [f for f in os.listdir('.') if f.endswith('.json')]
   if not json_files:
      print("No JSON files found in the current directory.")
      return

   # Use questionary to select a file with arrow navigation
   selected_file = questionary.select(
      "Select a JSON file:",
      choices=json_files
   ).ask()

   if not selected_file:
      print("No file selected. Exiting.")
      return

   # 2. Prompt for inputs with validation for 'source'
   source = questionary.text(
      "Enter source (only 'youtube' is allowed):",
      validate=lambda text: text.lower() == "youtube" or "Source must be 'youtube'"
   ).ask()

   if source.lower() != "youtube":
      print("Invalid source. Exiting.")
      return

   video_id = questionary.text("Enter the video id:").ask()
   make = questionary.text("What's the make of the car?").ask()
   model = questionary.text("What's the model of the car?").ask()
   year_input = questionary.text("What's the year? (Enter a comma separated value for a range)").ask()

   # Parse year input into a list of integers
   try:
      year_parts = [int(y.strip()) for y in year_input.split(',') if y.strip()]
   except ValueError:
      print("Invalid year input. Please enter comma separated numbers.")
      return

   # 3. Process the selected JSON file and transform its content
   output_data = []
   with open(selected_file, 'r', encoding='utf-8') as infile:
      for line in infile:
            line = line.strip()
            if not line:
               continue
            try:
               comment_obj = json.loads(line)
               transformed_obj = {
                  "source": source,
                  "id": video_id,
                  "make": make,
                  "model": model,
                  "year": year_parts,
                  "text": comment_obj.get("text", ""),
                  "timestamp": int(float(comment_obj.get("time_parsed", 0)))
               }
               output_data.append(transformed_obj)
            except json.JSONDecodeError as e:
               print(f"Error decoding JSON: {e}")
               continue

   # Save the transformed data into a new file
   output_filename = "output_" + make + "_" + model + ".json"
   with open(output_filename, 'w', encoding='utf-8') as outfile:
      json.dump(output_data, outfile, indent=2, ensure_ascii=False)

   print(f"Formatted data written to {output_filename}")

if __name__ == "__main__":
   main()
