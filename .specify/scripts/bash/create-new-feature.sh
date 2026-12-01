#!/usr/bin/env bash

set -e

JSON_MODE=false
DRY_RUN=false
ALLOW_EXISTING=false
BASE_BRANCH=""
ARGS=()
i=1
while [ $i -le $# ]; do
    arg="${!i}"
    case "$arg" in
        --json)
            JSON_MODE=true
            ;;
        --dry-run)
            DRY_RUN=true
            ;;
        --allow-existing-branch)
            ALLOW_EXISTING=true
            ;;
        --base)
            if [ $((i + 1)) -gt $# ]; then
                echo 'Error: --base requires a value' >&2
                exit 1
            fi
            i=$((i + 1))
            next_arg="${!i}"
            if [[ "$next_arg" == --* ]]; then
                echo 'Error: --base requires a value' >&2
                exit 1
            fi
            BASE_BRANCH="$next_arg"
            ;;
        --help|-h)
            cat <<'EOF'
Usage: create-new-feature.sh [--json] [--dry-run] [--allow-existing-branch]
                             [--base <branch>] <TICKET> [TYPE] <DESCRIPTION...>

Create a feature branch and spec directory from a Jira ticket.

Arguments:
  TICKET        Jira ticket id (e.g., VRS-2134). Required. Pattern: ^[A-Z][A-Z0-9]+-[0-9]+$
  TYPE          Branch type. Optional, default: feat.
                Enum: feat|feature|fix|bugfix|hotfix|chore|refactor|docs|test|release|dev|debug
                If the 2nd positional arg does not match the enum, it is treated as
                the first word of DESCRIPTION and TYPE defaults to feat.
  DESCRIPTION   1+ words describing the feature. Used to derive the branch suffix.

Options:
  --json                    Output result as JSON.
  --dry-run                 Compute names and paths without creating branch, dir, or files.
  --allow-existing-branch   Reuse an existing branch/directory if it already exists.
  --base <branch>           Base branch to fork from. Default: master.
  --help, -h                Show this help message.

Result:
  BRANCH_NAME   <type>/<TICKET>-<suffix>     e.g., feat/VRS-2134-user-auth
  FEATURE_DIR   specs/<TICKET>-<suffix>      e.g., specs/VRS-2134-user-auth

Examples:
  create-new-feature.sh VRS-2134 feat "Add user authentication"
  create-new-feature.sh VRS-1967 bugfix "Drop filters on panic"
  create-new-feature.sh VRS-9999 "Add OAuth2 login"            # type defaults to feat
  create-new-feature.sh --base develop VRS-2134 chore "Refactor api"
  create-new-feature.sh --dry-run --json VRS-2134 feat "Add auth"
EOF
            exit 0
            ;;
        *)
            ARGS+=("$arg")
            ;;
    esac
    i=$((i + 1))
done

# Resolve repo root early so errors surface before any validation output.
SCRIPT_DIR="$(CDPATH="" cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/common.sh"

REPO_ROOT=$(get_repo_root) || exit 1

# --- Validate positional args -------------------------------------------------

if [ ${#ARGS[@]} -lt 1 ]; then
    echo "Error: TICKET is required. Pattern: ^[A-Z][A-Z0-9]+-[0-9]+\$ (e.g., VRS-2134)" >&2
    echo "Usage: $0 [--json] [--dry-run] [--allow-existing-branch] [--base <branch>] <TICKET> [TYPE] <DESCRIPTION...>" >&2
    exit 1
fi

TICKET="${ARGS[0]}"
if ! printf '%s' "$TICKET" | grep -Eq '^[A-Z][A-Z0-9]+-[0-9]+$'; then
    echo "Error: Invalid TICKET '$TICKET'. Expected pattern: ^[A-Z][A-Z0-9]+-[0-9]+\$ (e.g., VRS-2134)" >&2
    exit 1
fi

# Enum of valid branch types. `feature` and `fix` are normalised to canonical names.
VALID_TYPES="feat feature fix bugfix hotfix chore refactor docs test release dev debug"

BRANCH_TYPE=""
DESCRIPTION_WORDS=()
if [ ${#ARGS[@]} -ge 2 ]; then
    candidate="${ARGS[1]}"
    if printf '%s' "$candidate" | grep -Eq '^[a-z]+$' \
       && printf '%s' "$VALID_TYPES" | tr ' ' '\n' | grep -Fxq "$candidate"; then
        BRANCH_TYPE="$candidate"
        DESCRIPTION_WORDS=("${ARGS[@]:2}")
    else
        BRANCH_TYPE="feat"
        DESCRIPTION_WORDS=("${ARGS[@]:1}")
    fi
else
    BRANCH_TYPE="feat"
fi

# Normalise aliases to canonical type names
case "$BRANCH_TYPE" in
    feature) BRANCH_TYPE="feat" ;;
    fix)     BRANCH_TYPE="bugfix" ;;
esac

if [ ${#DESCRIPTION_WORDS[@]} -lt 1 ]; then
    echo "Error: DESCRIPTION is required (at least one word after TICKET and optional TYPE)" >&2
    exit 1
fi

FEATURE_DESCRIPTION="${DESCRIPTION_WORDS[*]}"
FEATURE_DESCRIPTION=$(printf '%s' "$FEATURE_DESCRIPTION" | sed -E 's/^[[:space:]]+|[[:space:]]+$//g')
if [ -z "$FEATURE_DESCRIPTION" ]; then
    echo "Error: Feature description cannot be empty or contain only whitespace" >&2
    exit 1
fi

# --- Branch-name generation (preserved from original) ------------------------

clean_branch_name() {
    local name="$1"
    printf '%s' "$name" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9]/-/g' | sed 's/-\+/-/g' | sed 's/^-//' | sed 's/-$//'
}

generate_branch_name() {
    local description="$1"

    local stop_words="^(i|a|an|the|to|for|of|in|on|at|by|with|from|is|are|was|were|be|been|being|have|has|had|do|does|did|will|would|should|could|can|may|might|must|shall|this|that|these|those|my|your|our|their|want|need|add|get|set)$"

    local clean_name
    clean_name=$(printf '%s' "$description" | tr '[:upper:]' '[:lower:]' | sed 's/[^a-z0-9]/ /g')

    local meaningful_words=()
    for word in $clean_name; do
        [ -z "$word" ] && continue
        if ! printf '%s' "$word" | grep -qiE "$stop_words"; then
            if [ ${#word} -ge 3 ]; then
                meaningful_words+=("$word")
            elif printf '%s' "$description" | grep -qw -- "$(printf '%s' "$word" | tr '[:lower:]' '[:upper:]')"; then
                meaningful_words+=("$word")
            fi
        fi
    done

    if [ ${#meaningful_words[@]} -gt 0 ]; then
        local max_words=3
        if [ ${#meaningful_words[@]} -eq 4 ]; then max_words=4; fi

        local result=""
        local count=0
        for word in "${meaningful_words[@]}"; do
            if [ $count -ge $max_words ]; then break; fi
            if [ -n "$result" ]; then result="$result-"; fi
            result="$result$word"
            count=$((count + 1))
        done
        printf '%s' "$result"
    else
        local cleaned
        cleaned=$(clean_branch_name "$description")
        printf '%s' "$cleaned" | tr '-' '\n' | grep -v '^$' | head -3 | tr '\n' '-' | sed 's/-$//'
    fi
}

BRANCH_SUFFIX=$(generate_branch_name "$FEATURE_DESCRIPTION")

if [ -z "$BRANCH_SUFFIX" ]; then
    echo "Error: Could not derive a meaningful branch suffix from description: $FEATURE_DESCRIPTION" >&2
    exit 1
fi

BRANCH_NAME="${BRANCH_TYPE}/${TICKET}-${BRANCH_SUFFIX}"
FEATURE_DIR_NAME="${TICKET}-${BRANCH_SUFFIX}"

cd "$REPO_ROOT"

SPECS_DIR="$REPO_ROOT/specs"
FEATURE_DIR="$SPECS_DIR/$FEATURE_DIR_NAME"
SPEC_FILE="$FEATURE_DIR/spec.md"

[ -z "$BASE_BRANCH" ] && BASE_BRANCH="master"

# GitHub enforces a 244-byte limit on branch names.
MAX_BRANCH_LENGTH=244
if [ ${#BRANCH_NAME} -gt $MAX_BRANCH_LENGTH ]; then
    PREFIX_LENGTH=$(( ${#BRANCH_TYPE} + 1 + ${#TICKET} + 1 ))
    MAX_SUFFIX_LENGTH=$((MAX_BRANCH_LENGTH - PREFIX_LENGTH))
    TRUNCATED_SUFFIX=$(printf '%s' "$BRANCH_SUFFIX" | cut -c1-$MAX_SUFFIX_LENGTH | sed 's/-$//')
    ORIGINAL_BRANCH_NAME="$BRANCH_NAME"
    BRANCH_NAME="${BRANCH_TYPE}/${TICKET}-${TRUNCATED_SUFFIX}"
    FEATURE_DIR="$SPECS_DIR/${TICKET}-${TRUNCATED_SUFFIX}"
    SPEC_FILE="$FEATURE_DIR/spec.md"
    >&2 echo "[specify] Warning: Branch name exceeded GitHub's 244-byte limit"
    >&2 echo "[specify] Original: $ORIGINAL_BRANCH_NAME (${#ORIGINAL_BRANCH_NAME} bytes)"
    >&2 echo "[specify] Truncated to: $BRANCH_NAME (${#BRANCH_NAME} bytes)"
fi

# --- Apply (skip on dry-run) -------------------------------------------------

if [ "$DRY_RUN" != true ]; then
    # Working tree must be clean before switching branches.
    if ! git diff --quiet --ignore-submodules || ! git diff --cached --quiet --ignore-submodules; then
        >&2 echo "Error: Working tree has uncommitted changes. Commit or stash before creating a feature branch." >&2
        git -C "$REPO_ROOT" status --short >&2 2>/dev/null || true
        exit 1
    fi

    # Verify base branch exists locally.
    if ! git show-ref --verify --quiet "refs/heads/$BASE_BRANCH"; then
        >&2 echo "Error: Base branch '$BASE_BRANCH' does not exist locally." >&2
        >&2 echo "Create it first: git branch $BASE_BRANCH origin/$BASE_BRANCH" >&2
        exit 1
    fi

    # Handle existing target branch.
    if git show-ref --verify --quiet "refs/heads/$BRANCH_NAME"; then
        if [ "$ALLOW_EXISTING" != true ]; then
            >&2 echo "Error: Branch '$BRANCH_NAME' already exists. Use --allow-existing-branch to reuse it." >&2
            exit 1
        fi
        git checkout "$BRANCH_NAME" >/dev/null
        REUSED_BRANCH=1
    else
        git checkout "$BASE_BRANCH" >/dev/null
        git checkout -b "$BRANCH_NAME" >/dev/null
        REUSED_BRANCH=0
    fi

    # Feature directory.
    if [ -d "$FEATURE_DIR" ] && [ "$ALLOW_EXISTING" != true ]; then
        >&2 echo "Error: Feature directory '$FEATURE_DIR' already exists. Use --allow-existing-branch to reuse it." >&2
        exit 1
    fi

    mkdir -p "$FEATURE_DIR"

    if [ ! -f "$SPEC_FILE" ]; then
        TEMPLATE=$(resolve_template "spec-template" "$REPO_ROOT") || true
        if [ -n "$TEMPLATE" ] && [ -f "$TEMPLATE" ]; then
            cp "$TEMPLATE" "$SPEC_FILE"
        else
            echo "Warning: Spec template not found; created empty spec file" >&2
            touch "$SPEC_FILE"
        fi
    fi

    _persist_feature_json "$REPO_ROOT" "$FEATURE_DIR"

    printf '# To persist in your shell: export SPECIFY_FEATURE=%q\n' "$FEATURE_DIR_NAME" >&2
    printf '#                           export SPECIFY_FEATURE_DIRECTORY=%q\n' "$FEATURE_DIR" >&2
fi

# --- Output ------------------------------------------------------------------

if $JSON_MODE; then
    payload() {
        local branch="$1" spec="$2" ticket="$3" type="$4" dir="$5"
        if command -v jq >/dev/null 2>&1; then
            jq -cn \
                --arg branch_name "$branch" \
                --arg spec_file "$spec" \
                --arg ticket "$ticket" \
                --arg type "$type" \
                --arg feature_dir "$dir" \
                '{BRANCH_NAME:$branch_name,SPEC_FILE:$spec_file,TICKET:$ticket,TYPE:$type,FEATURE_DIR:$feature_dir}'
        else
            printf '{"BRANCH_NAME":"%s","SPEC_FILE":"%s","TICKET":"%s","TYPE":"%s","FEATURE_DIR":"%s"}\n' \
                "$(json_escape "$branch")" "$(json_escape "$spec")" \
                "$(json_escape "$ticket")" "$(json_escape "$type")" \
                "$(json_escape "$dir")"
        fi
    }
    if [ "$DRY_RUN" = true ]; then
        payload "$BRANCH_NAME" "$SPEC_FILE" "$TICKET" "$BRANCH_TYPE" "$FEATURE_DIR"
    else
        payload "$BRANCH_NAME" "$SPEC_FILE" "$TICKET" "$BRANCH_TYPE" "$FEATURE_DIR"
    fi
else
    echo "BRANCH_NAME: $BRANCH_NAME"
    echo "SPEC_FILE:   $SPEC_FILE"
    echo "TICKET:      $TICKET"
    echo "TYPE:        $BRANCH_TYPE"
    echo "BASE:        $BASE_BRANCH"
    echo "FEATURE_DIR: $FEATURE_DIR"
    if [ "$DRY_RUN" != true ]; then
        printf '# To persist in your shell: export SPECIFY_FEATURE=%q\n' "$FEATURE_DIR_NAME"
        printf '#                           export SPECIFY_FEATURE_DIRECTORY=%q\n' "$FEATURE_DIR"
    fi
fi
