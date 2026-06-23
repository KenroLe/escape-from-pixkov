#!/bin/bash

# Ensure the script is run from the repository root
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

echo "=== Updating Client Assets ==="

# Create target directories if they don't exist
mkdir -p client/assets/guns
mkdir -p client/assets/helmets
mkdir -p client/assets/torso

# Copy assets
if [ -d "assets" ]; then
    echo "Copying PNG assets from assets/ to client/assets/..."
    
    # Copy main assets
    find assets -maxdepth 1 -name "*.png" -exec cp {} client/assets/ \;
    
    # Copy subfolder assets if they exist
    for dir in guns helmets torso; do
        if [ -d "assets/$dir" ]; then
            find "assets/$dir" -name "*.png" -exec cp {} "client/assets/$dir/" \;
        fi
    done
    
    echo "✓ Assets synchronized successfully!"
else
    echo "Error: Source 'assets' directory not found!"
    exit 1
fi
