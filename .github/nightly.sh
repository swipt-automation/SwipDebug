#!/usr/bin/env bash

set -euo pipefail

source .github/github.sh

calculate_version() {
  local stable major minor patch previous
  VERSION=$(sed -n 's/^[[:space:]]*MARKETING_VERSION = \([0-9.]*\);$/\1/p' SwipDebug.xcodeproj/project.pbxproj | sort -V | tail -1)
  stable=$(stable_tag)
  if [ -n "$stable" ]; then
    IFS=. read -r major minor patch <<< "$stable"
    VERSION=$(printf '%s\n' "$VERSION" "$major.$minor.$((patch + 1))" | sort -V | tail -1)
  fi

  PREVIOUS_TAG=$(git tag -l --format='%(objectname)' nightly)
  previous=$(nightly_build)
  APP_CHANGED=true
  BUILD_NUMBER=$((previous + 1))
  if [ -n "$previous" ] && git diff --quiet 'nightly^' HEAD -- SwipDebug SwipDebug.xcodeproj internal libswipdebug ffi.json go.mod go.sum Makefile .gitmodules; then
    if retry gh release download nightly -p metadata.json -O - | jq -e --arg v "$VERSION" --argjson n "$previous" '.version == $v and .build == $n' > /dev/null; then
      APP_CHANGED=false
      BUILD_NUMBER=$previous
    fi
  fi
}

nightly_tree() (
  local dir
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' EXIT
  export GIT_INDEX_FILE="$dir/index"
  git read-tree HEAD
  # SwiftPM clones the submodules of a package along with it.
  git update-index --force-remove -- .gitmodules SwipDebug/Resources/DeveloperDiskImage
  git write-tree
)

publish_nightly() {
  local stable notes tree commit draft previous
  local parents=(-p "$SOURCE")
  if [ "$APP_CHANGED" = false ] && [ "$(git rev-parse "$PREVIOUS_TAG^")" = "$SOURCE" ]; then
    return
  fi
  stable=$(stable_tag)
  notes=$(git log --format='* %s' "${stable:+$stable..}HEAD")
  # Package.resolved pins a commit even when the dependency refers to a moving tag.
  if [ -n "$PREVIOUS_TAG" ]; then
    parents+=(-p "$PREVIOUS_TAG^{commit}")
  fi
  tree=$(nightly_tree)
  commit=$(git commit-tree "$tree" "${parents[@]}" -m "Nightly build $BUILD_NUMBER")
  retry git push --force-with-lease="refs/tags/nightly:$PREVIOUS_TAG" origin "$commit:refs/tags/nightly"
  git tag -f nightly "$commit"
  if [ "$APP_CHANGED" = false ]; then
    retry gh release edit nightly --target "$commit" --notes "$notes"
    return
  fi
  draft=$(retry create_draft nightly-draft --prerelease --target "$commit" --title "Nightly build" --notes "$notes" \
    build/SwipDebug.ipa build/SwipDebug.tipa build/SwipDebug-iphoneos-arm64.deb build/SwipDebug-iphoneos-arm64e.deb \
    build/SwipDebug-iOS.dSYMs.zip build/metadata.json)
  if previous=$(retry gh api "repos/$GITHUB_REPOSITORY/releases/tags/nightly" --jq .url); then
    retry delete "$previous"
  fi
  retry gh api -X PATCH "$draft" -f tag_name=nightly -F draft=false > /dev/null
}

SOURCE=$(git rev-parse HEAD)
case "$1" in
  version)
    calculate_version
    echo "app_changed=$APP_CHANGED"
    echo "version=$VERSION"
    echo "build_number=$BUILD_NUMBER"
    echo "previous_tag=$PREVIOUS_TAG"
    ;;
  publish)
    publish_nightly
    ;;
  local)
    git fetch --tags origin main '+refs/tags/nightly*:refs/tags/nightly*'
    if [ "$(git branch --show-current)" != main ] || [ "$SOURCE" != "$(git rev-parse origin/main)" ] || [ -n "$(git status --porcelain)" ]; then
      echo "Publish nightly from a clean main branch synced with origin/main" >&2
      exit 1
    fi
    GITHUB_REPOSITORY=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
    export GITHUB_REPOSITORY
    calculate_version
    if [ "$APP_CHANGED" = true ]; then
      git submodule update --init
      make lib archive_nightly VERSION="$VERSION" BUILD_NUMBER="$BUILD_NUMBER"
      if [ "$SOURCE" != "$(git rev-parse HEAD)" ] || [ -n "$(git status --porcelain)" ]; then
        echo "The checkout changed during the build" >&2
        exit 1
      fi
    fi
    publish_nightly
    ;;
esac
