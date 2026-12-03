#!/bin/bash
set -e

# Colors for output
GREEN='\033[0;32m'
YELLOW='\033[0;33m'
RED='\033[0;31m'
NC='\033[0m' # No Color

echo_info() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

echo_warn() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

echo_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

INSTALL_DIR="/usr/local/bin"
TARGET_NAME="mihosh"

detect_system() {
    OS="$(uname -s)"
    ARCH="$(uname -m)"

    case "$OS" in
        Linux)
            OS_TYPE="linux"
            ;;
        Darwin)
            OS_TYPE="darwin"
            ;;
        *)
            echo_error "Unsupported operating system: $OS"
            exit 1
            ;;
    esac

    case "$ARCH" in
        x86_64)
            ARCH_TYPE="amd64"
            ;;
        aarch64|arm64)
            ARCH_TYPE="arm64"
            ;;
        *)
            echo_error "Unsupported architecture: $ARCH"
            exit 1
            ;;
    esac

    BINARY_NAME="mihosh-${OS_TYPE}-${ARCH_TYPE}"
    echo_info "Detected System: $OS_TYPE $ARCH_TYPE"
}

release_asset_sha256() {
    # Read only the selected asset object in the release metadata. Quoted JSON
    # strings must stay intact so release notes cannot look like asset metadata.
    awk -v wanted_name="$1" -v wanted_url="$2" '
        {
            remaining = $0
            while (match(remaining, /"([^"\\]|\\.)*"|[][{}:,]|[^[:space:]"{}:,\[\]]+/)) {
                token = substr(remaining, RSTART, RLENGTH)
                remaining = substr(remaining, RSTART + RLENGTH)
                if (token == "{" || token == "[") {
                    if (depth == 1 && token == "[" && key == "\"assets\"" && prev == ":") assets = 1
                    if (depth == 2 && assets && token == "{") name = link = digest = ""
                    depth++
                } else if (token == "}" || token == "]") {
                    if (depth == 3 && assets && token == "}" && name == wanted_name && link == wanted_url) {
                        selected = digest
                        matches++
                    }
                    if (depth == 2) assets = 0
                    depth--
                } else if (token == ":") {
                    key = prev
                } else if (depth == 3 && assets && prev == ":" && token ~ /^"/) {
                    value = substr(token, 2, length(token) - 2)
                    if (key == "\"name\"") name = value
                    if (key == "\"browser_download_url\"") link = value
                    if (key == "\"digest\"") digest = value
                }
                prev = token
            }
        }
        END {
            if (matches != 1 || length(selected) != 71 || selected !~ /^sha256:[0-9a-fA-F]+$/) exit 1
            print tolower(substr(selected, 8))
        }' <<< "$RELEASE"
}

verify_release_archive() {
    local archive="$1" asset="$2" expected actual
    if ! expected=$(release_asset_sha256 "$asset" "$DOWNLOAD_URL/$asset"); then
        echo_error "No SHA-256 digest available for $asset. Only verified release assets can be installed."
        exit 1
    fi
    if command -v sha256sum >/dev/null 2>&1; then
        actual=$(sha256sum < "$archive")
    elif command -v shasum >/dev/null 2>&1; then
        actual=$(shasum -a 256 < "$archive")
    else
        echo_error "SHA-256 verification requires sha256sum or shasum."
        exit 1
    fi
    if [ "${actual%% *}" != "$expected" ]; then
        echo_error "SHA-256 mismatch for $asset."
        exit 1
    fi
}

do_install() {
    detect_system

    # 2. Get Latest Version
    echo_info "Checking latest version..."
    LATEST_RELEASE_URL="https://api.github.com/repos/AimAI-Labs/mihosh/releases/latest"
    if ! RELEASE=$(curl -fsSL "$LATEST_RELEASE_URL"); then
        echo_error "Failed to fetch latest version info."
        exit 1
    fi
    VERSION=$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' <<< "$RELEASE")
    if ! [[ "$VERSION" =~ ^v[0-9][0-9A-Za-z.+-]*$ ]]; then
        echo_error "Failed to fetch latest version info."
        exit 1
    fi

    echo_info "Latest version: $VERSION"

    # Check if already installed and up-to-date
    if command -v "$TARGET_NAME" >/dev/null 2>&1; then
        CURRENT_VERSION=$("$TARGET_NAME" version 2>/dev/null | awk '{print $2}')
        if [ "${CURRENT_VERSION#v}" = "${VERSION#v}" ]; then
            echo_info "$TARGET_NAME is already up to date (version $VERSION). Skip installation."
            return 0
        else
            echo_info "Found existing version: ${CURRENT_VERSION:-unknown}. Upgrading to $VERSION..."
        fi
    fi

    # 3. Construct Download URL
    DOWNLOAD_URL="https://github.com/AimAI-Labs/mihosh/releases/download/${VERSION}"
    ASSET_NAME="${BINARY_NAME}-${VERSION//+/_}.gz"

    # 4. Download and Install
    TMP_DIR=$(mktemp -d)
    trap 'rm -rf -- "$TMP_DIR"' EXIT
    ARCHIVE_FILE="${TMP_DIR}/${ASSET_NAME}"
    EXTRACTED_BINARY="${TMP_DIR}/${TARGET_NAME}"
    CURL_ERR="${TMP_DIR}/curl.err"

    echo_info "Downloading ${ASSET_NAME} from ${DOWNLOAD_URL}..."
    if DOWNLOAD_STATUS=$(curl -fLsS -w '%{http_code}' -o "$ARCHIVE_FILE" "$DOWNLOAD_URL/$ASSET_NAME" 2>"$CURL_ERR"); then
        verify_release_archive "$ARCHIVE_FILE" "$ASSET_NAME"
        gzip -dc "$ARCHIVE_FILE" > "$EXTRACTED_BINARY"
    elif [ "$DOWNLOAD_STATUS" = 404 ]; then
        # Legacy tarballs are supported when their release metadata has a digest.
        LEGACY_ASSET="${BINARY_NAME}.tar.gz"
        ARCHIVE_FILE="${TMP_DIR}/${LEGACY_ASSET}"
        if ! curl -fLsS -o "$ARCHIVE_FILE" "$DOWNLOAD_URL/$LEGACY_ASSET"; then
            echo_error "Download failed. Please check your internet connection or if the asset exists for your architecture."
            exit 1
        fi
        verify_release_archive "$ARCHIVE_FILE" "$LEGACY_ASSET"
        tar -xzf "$ARCHIVE_FILE" -C "$TMP_DIR"
        EXTRACTED_BINARY=$(find "$TMP_DIR" -type f -name "${TARGET_NAME}" | head -n 1)
        if [ -z "$EXTRACTED_BINARY" ]; then
            EXTRACTED_BINARY=$(find "$TMP_DIR" -type f -perm -u+x ! -name "*.tar.gz" | head -n 1)
        fi
    else
        [ -s "$CURL_ERR" ] && cat "$CURL_ERR" >&2
        echo_error "Download failed. Please check your internet connection or if the asset exists for your architecture."
        exit 1
    fi

    if [ ! -s "$EXTRACTED_BINARY" ]; then
        echo_error "Could not find binary in the downloaded archive."
        exit 1
    fi

    chmod +x "$EXTRACTED_BINARY"

    echo_info "Installing to ${INSTALL_DIR}/${TARGET_NAME}..."
    if [ ! -d "$INSTALL_DIR" ] && ! mkdir -p "$INSTALL_DIR" 2>/dev/null; then
        echo_info "Sudo permission required to create ${INSTALL_DIR}"
        sudo mkdir -p "$INSTALL_DIR"
    fi
    if [ -w "$INSTALL_DIR" ]; then
        mv -f "$EXTRACTED_BINARY" "${INSTALL_DIR}/${TARGET_NAME}"
    else
        echo_info "Sudo permission required to install to ${INSTALL_DIR}"
        sudo mv -f "$EXTRACTED_BINARY" "${INSTALL_DIR}/${TARGET_NAME}"
    fi

    echo_info "Installation completed successfully!"
    echo_info "Run 'mihosh' to start."
}

do_uninstall() {
    echo_info "Starting uninstallation of mihosh..."

    TARGET_PATH="${INSTALL_DIR}/${TARGET_NAME}"
    if [ ! -f "$TARGET_PATH" ] && command -v "$TARGET_NAME" >/dev/null 2>&1; then
        TARGET_PATH=$(command -v "$TARGET_NAME")
    fi

    if [ -f "$TARGET_PATH" ]; then
        echo_info "Removing binary: $TARGET_PATH"
        if [ -w "$(dirname "$TARGET_PATH")" ]; then
            rm -f "$TARGET_PATH"
        else
            echo_info "Sudo permission required to remove $TARGET_PATH"
            sudo rm -f "$TARGET_PATH"
        fi
        echo_info "Binary file removed successfully."
    else
        echo_warn "No $TARGET_NAME binary found in system path."
    fi

    CONFIG_DIR="${HOME}/.mihosh"
    if [ -d "$CONFIG_DIR" ]; then
        CONFIRM_RM_CONFIG=""
        IF_PROMPTED=0

        if [ -t 0 ]; then
            IF_PROMPTED=1
            echo_warn "The configuration directory ($CONFIG_DIR) contains your settings and profiles."
            read -rp "Do you want to delete config directory ($CONFIG_DIR)? [y/N]: " CONFIRM_RM_CONFIG
        elif (exec 3</dev/tty) 2>/dev/null; then
            IF_PROMPTED=1
            echo_warn "The configuration directory ($CONFIG_DIR) contains your settings and profiles."
            read -rp "Do you want to delete config directory ($CONFIG_DIR)? [y/N]: " CONFIRM_RM_CONFIG </dev/tty
        fi

        if [ "$IF_PROMPTED" -eq 1 ]; then
            case "$CONFIRM_RM_CONFIG" in
                [yY][eE][sS]|[yY])
                    rm -rf "$CONFIG_DIR"
                    echo_info "Config directory deleted: $CONFIG_DIR"
                    ;;
                *)
                    echo_info "Config directory preserved: $CONFIG_DIR"
                    ;;
            esac
        else
            echo_info "Non-interactive mode, preserving config directory: $CONFIG_DIR"
        fi
    fi

    echo_info "mihosh uninstallation completed."
}

show_help() {
    echo "Mihosh Installer / Uninstaller"
    echo ""
    echo "Usage: ./install.sh [OPTION]"
    echo ""
    echo "Options:"
    echo "  -i, --install      Install or upgrade mihosh (default)"
    echo "  -u, --uninstall    Uninstall mihosh"
    echo "  -h, --help         Show this help message"
}

show_menu() {
    while true; do
        echo -e "${GREEN}"
        cat << 'EOF'
  __  __ _ _                _     
 |  \/  (_) |              | |    
 | \  / |_| |__   ___  ___ | |__  
 | |\/| | |  _ \ / _ \/ __||  _ \ 
 | |  | | | | | | (_) \__ \| | | |
 |_|  |_|_|_| |_|\___/|___/|_| |_|
EOF
        echo -e "${NC}"
        echo "================================="
        echo "1) Install / Upgrade mihosh"
        echo "2) Uninstall mihosh"
        echo "q) Quit"
        echo "---------------------------------"
        read -rp "Please select an option [1-2, q]: " CHOICE
        case "$CHOICE" in
            1)
                do_install
                break
                ;;
            2)
                do_uninstall
                break
                ;;
            q|Q)
                echo_info "Exiting."
                exit 0
                ;;
            *)
                echo_warn "Invalid option: '$CHOICE'. Returning to menu..."
                echo ""
                ;;
        esac
    done
}

# Main entry point
case "$1" in
    -i|--install)
        do_install
        ;;
    -u|--uninstall)
        do_uninstall
        ;;
    -h|--help)
        show_help
        ;;
    "")
        if [ -t 0 ]; then
            show_menu
        else
            do_install
        fi
        ;;
    *)
        echo_error "Unknown option: $1"
        show_help
        exit 1
        ;;
esac
