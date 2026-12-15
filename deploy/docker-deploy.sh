#!/bin/bash
# =============================================================================
# WauleFlow-API Gateway Docker Deployment Preparation Script (Local Source Build)
# =============================================================================
# Prepares local Docker Compose deployment files from this repository:
#   - Uses local deploy/.env.example (never downloads upstream sub2api files)
#   - Generates secure secrets (JWT_SECRET, TOTP_ENCRYPTION_KEY, POSTGRES_PASSWORD)
#   - Generates a random admin login email (ADMIN_EMAIL)
#   - Creates necessary data directories
#
# After running this script, start or update services from local source with:
#   docker compose up -d --build
# =============================================================================

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
CURRENT_DIR="$(pwd -P)"

# Print colored message
print_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

print_success() {
    echo -e "${GREEN}[SUCCESS]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARNING]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Generate random secret
generate_secret() {
    openssl rand -hex 32
}

# Generate a random admin login email so new installs never use a guessable default
generate_admin_email() {
    local suffix
    suffix=$(openssl rand -hex 6) || return 1
    [ -n "$suffix" ] || return 1
    echo "admin-${suffix}@wauleflow.local"
}

# Check if command exists
command_exists() {
    command -v "$1" >/dev/null 2>&1
}

# In-place sed helper (GNU & BSD compatible)
sed_inplace() {
    local expr="$1"
    local file="$2"
    if sed --version >/dev/null 2>&1; then
        sed -i "$expr" "$file"
    else
        sed -i '' "$expr" "$file"
    fi
}

# Main installation function
main() {
    echo ""
    echo "=========================================="
    echo "  WauleFlow-API Deployment Preparation"
    echo "=========================================="
    echo ""

    # Check if openssl is available
    if ! command_exists openssl; then
        print_error "openssl is not installed. Please install openssl first."
        exit 1
    fi

    if [ ! -f "${SCRIPT_DIR}/.env.example" ]; then
        print_error "Local template ${SCRIPT_DIR}/.env.example not found."
        exit 1
    fi

    # Check if .env already exists
    if [ -f ".env" ]; then
        print_warning "Deployment .env already exists in current directory."
        read -p "Overwrite existing .env? (y/N): " -r
        echo
        if [[ ! $REPLY =~ ^[Yy]$ ]]; then
            print_info "Cancelled."
            exit 0
        fi
    fi

    # If invoked outside deploy/, generate a local docker-compose.yml pointing at REPO_ROOT.
    # Never overwrite the Git-tracked deploy/docker-compose.yml inside deploy/ to avoid git pull conflicts.
    if [ "${CURRENT_DIR}" != "${SCRIPT_DIR}" ]; then
        if [ -f "docker-compose.yml" ]; then
            print_warning "docker-compose.yml already exists in current directory; keeping existing file."
        else
            print_info "Generating docker-compose.yml from local repository template..."
            cp "${SCRIPT_DIR}/docker-compose.yml" docker-compose.yml
            local escaped_repo_root
            escaped_repo_root=$(printf '%s\n' "${REPO_ROOT}" | sed 's/[&/\]/\\&/g')
            sed_inplace "s|context: \.\.|context: ${escaped_repo_root}|g" docker-compose.yml
            print_success "Generated docker-compose.yml (build context: ${REPO_ROOT})"
        fi
        cp "${SCRIPT_DIR}/.env.example" .env.example
    else
        print_info "Running inside repository deploy/ directory; keeping Git-tracked docker-compose files intact."
    fi

    # Generate .env file with auto-generated secrets
    print_info "Generating secure secrets..."
    echo ""

    JWT_SECRET=$(generate_secret)
    TOTP_ENCRYPTION_KEY=$(generate_secret)
    POSTGRES_PASSWORD=$(generate_secret)
    ADMIN_EMAIL=$(generate_admin_email)

    cp "${SCRIPT_DIR}/.env.example" .env

    sed_inplace "s/^JWT_SECRET=.*/JWT_SECRET=${JWT_SECRET}/" .env
    sed_inplace "s/^TOTP_ENCRYPTION_KEY=.*/TOTP_ENCRYPTION_KEY=${TOTP_ENCRYPTION_KEY}/" .env
    sed_inplace "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=${POSTGRES_PASSWORD}/" .env
    sed_inplace "s/^ADMIN_EMAIL=.*/ADMIN_EMAIL=${ADMIN_EMAIL}/" .env

    # Create data directories
    print_info "Creating data directories..."
    mkdir -p data postgres_data redis_data
    print_success "Created data directories"

    # Set secure permissions for .env file (readable/writable only by owner)
    chmod 600 .env
    echo ""

    # Display completion message
    echo "=========================================="
    echo "  Preparation Complete!"
    echo "=========================================="
    echo ""
    echo "Generated secure credentials:"
    echo "  POSTGRES_PASSWORD:     ${POSTGRES_PASSWORD}"
    echo "  JWT_SECRET:            ${JWT_SECRET}"
    echo "  TOTP_ENCRYPTION_KEY:   ${TOTP_ENCRYPTION_KEY}"
    echo "  ADMIN_EMAIL:           ${ADMIN_EMAIL}  (admin login username)"
    echo ""
    print_warning "These credentials have been saved to .env file."
    print_warning "Please keep them secure and do not share publicly!"
    echo ""
    echo "Next steps (build & run from local source):"
    echo "  1. (Optional) Edit .env to customize configuration"
    echo "  2. Start services (builds local image automatically):"
    echo "     docker compose up -d --build"
    echo ""
    echo "  3. Update after git pull:"
    echo "     git -C \"${REPO_ROOT}\" pull && docker compose up -d --build"
    echo ""
    echo "  4. View logs:"
    echo "     docker compose logs -f wauleflow-api"
    echo ""
    echo "  5. Access Web UI:"
    echo "     http://localhost:8080"
    echo ""
    print_info "If admin password is not set in .env, it will be auto-generated."
    print_info "Check logs for the generated admin password on first startup."
    echo ""
}

# Run main function
main "$@"
