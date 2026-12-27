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
  git read-tree "$SOURCE"
  # SwiftPM clones the submodules of a package along with it.
  git update-index --force-remove -- .gitmodules SwipDebug/Resources/DeveloperDiskImage
  git write-tree
)

publish_nightly() {
  local stable notes current tree commit releases previous draft target
  local parents=(-p "$SOURCE")
  if [ "$APP_CHANGED" = false ] && [ "$(git rev-parse "$PREVIOUS_TAG^")" = "$SOURCE" ]; then
    return
  fi
  stable=$(stable_tag)
  notes=$(git log --format='* %s' "${stable:+$stable..}$SOURCE")
  current=$(git ls-remote --refs origin refs/tags/nightly | cut -f 1)
  if [ "$current" = "$PREVIOUS_TAG" ]; then
    # Package.resolved pins a commit even when the dependency refers to a moving tag.
    if [ -n "$PREVIOUS_TAG" ]; then
      parents+=(-p "$PREVIOUS_TAG^{commit}")
    fi
    tree=$(nightly_tree)
    commit=$(git commit-tree "$tree" "${parents[@]}" -m "Nightly build $BUILD_NUMBER")
    retry git push --force-with-lease="refs/tags/nightly:$PREVIOUS_TAG" origin "$commit:refs/tags/nightly"
    git tag -f nightly "$commit"
  elif [ -n "$current" ] && [ "$(git log -1 --format='%P %s' "$current")" = "$SOURCE${PREVIOUS_TAG:+ $PREVIOUS_TAG} Nightly build $BUILD_NUMBER" ]; then
    commit=$current
  else
    echo "The nightly tag has moved to a different build" >&2
    return 1
  fi
  if [ "$APP_CHANGED" = false ]; then
    retry gh release edit nightly --target "$commit" --notes "$notes"
    return
  fi

  releases=$(retry gh api "repos/$GITHUB_REPOSITORY/releases?per_page=100")
  read -r previous target <<< "$(jq -r '.[] | select(.tag_name == "nightly" and (.draft | not)) | [.url, .target_commitish] | @tsv' <<< "$releases")"
  if [ "$target" = "$commit" ]; then
    echo "Nightly build $BUILD_NUMBER already published"
    return
  fi
  read -r draft target <<< "$(jq -r '.[] | select(.draft and .tag_name == "nightly-draft") | [.url, .target_commitish] | @tsv' <<< "$releases")"
  if [ -n "$draft" ] && [ "$target" != "$commit" ]; then
    retry delete "$draft"
    draft=
  fi
  if [ -z "$draft" ]; then
    draft=$(retry gh api "repos/$GITHUB_REPOSITORY/releases" -f tag_name=nightly-draft -f target_commitish="$commit" \
      -F prerelease=true -F draft=true -f name="Nightly build" -f body="$notes" --jq .url)
  fi
  upload_assets "$draft" build/SwipDebug.ipa build/SwipDebug.tipa build/SwipDebug-iphoneos-arm64.deb \
    build/SwipDebug-iphoneos-arm64e.deb build/SwipDebug-iOS.dSYMs.zip build/metadata.json
  if [ "$(git ls-remote --refs origin refs/tags/nightly | cut -f 1)" != "$commit" ]; then
    echo "The nightly tag changed during upload" >&2
    return 1
  fi
  if [ -n "$previous" ]; then
    retry delete "$previous"
  fi
  retry gh api -X PATCH "$draft" -f tag_name=nightly -F draft=false --jq .html_url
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
  upload)
    read -r SOURCE BUILD_NUMBER APP_CHANGED PREVIOUS_TAG < build/nightly
    GITHUB_REPOSITORY=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
    export GITHUB_REPOSITORY
    publish_nightly
    ;;
  build)
    git fetch --tags origin main '+refs/tags/nightly*:refs/tags/nightly*'
    if [ "$(git branch --show-current)" != main ] || [ "$SOURCE" != "$(git rev-parse origin/main)" ] || [ -n "$(git status --porcelain)" ]; then
      echo "Publish nightly from a clean main branch synced with origin/main" >&2
      exit 1
    fi
    calculate_version
    if [ "$APP_CHANGED" = true ]; then
      GITHUB_REPOSITORY=$(gh repo view --json nameWithOwner --jq .nameWithOwner)
      export GITHUB_REPOSITORY
      git submodule update --init
      rm -f build/nightly
      make lib archive_nightly VERSION="$VERSION" BUILD_NUMBER="$BUILD_NUMBER"
      if [ "$SOURCE" != "$(git rev-parse HEAD)" ] || [ -n "$(git status --porcelain)" ]; then
        echo "The checkout changed during the build" >&2
        exit 1
      fi
    fi
    mkdir -p build
    echo "$SOURCE $BUILD_NUMBER $APP_CHANGED $PREVIOUS_TAG" > build/nightly
    ;;
esac
