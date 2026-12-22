#!/bin/sh
# Builds the Trackerator plugin and installs it into JetBrains IDEs on macOS.
# The result is the same as choosing the plugin's zip with Settings | Plugins |
# Install Plugin from Disk…, except that an IDE which is already running loads
# the new plugin only after it restarts.
#
#   install-plugin.sh [IDE.app ...]
#
# With no arguments, the script installs into GoLand and IntelliJ IDEA in
# /Applications, whichever are present. The build runs on GoLand's bundled
# JetBrains Runtime unless JAVA_HOME names another JDK.
set -eu

name=trackerator-intellij

if [ $# -eq 0 ]; then
	for app in /Applications/GoLand.app "/Applications/IntelliJ IDEA.app"; do
		if [ -d "$app" ]; then
			set -- "$@" "$app"
		fi
	done
	if [ $# -eq 0 ]; then
		echo "install-plugin: found neither GoLand nor IntelliJ IDEA in /Applications" >&2
		exit 1
	fi
fi
for app in "$@"; do
	if [ ! -f "$app/Contents/Resources/product-info.json" ]; then
		echo "install-plugin: $app is not a JetBrains IDE; it has no Contents/Resources/product-info.json" >&2
		exit 1
	fi
done

cd "$(dirname "$0")"
JAVA_HOME=${JAVA_HOME:-/Applications/GoLand.app/Contents/jbr/Contents/Home}
export JAVA_HOME
# Remove zips of earlier plugin versions so that exactly one remains.
rm -rf build/distributions
./gradlew --quiet buildPlugin
zip=$(echo build/distributions/$name-*.zip)

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
unzip -q "$zip" -d "$scratch"
if [ ! -d "$scratch/$name/lib" ]; then
	echo "install-plugin: $zip does not contain $name/lib" >&2
	exit 1
fi

for app in "$@"; do
	info="$app/Contents/Resources/product-info.json"
	# The IDE keeps its settings and plugins in a directory named for the
	# product and its major version, such as GoLand2026.3.
	data=$(plutil -extract dataDirectoryName raw "$info") || {
		echo "install-plugin: can't read dataDirectoryName from $info" >&2
		exit 1
	}
	plugins="$HOME/Library/Application Support/JetBrains/$data/plugins"
	mkdir -p "$plugins"
	rm -rf "${plugins:?}/$name"
	cp -R "$scratch/$name" "$plugins/$name"
	echo "Installed $(basename "$zip") in $plugins."
	if pgrep -q -f "$app/Contents/MacOS/"; then
		echo "$(basename "$app" .app) is running. Restart it to load the new plugin."
	fi
done
