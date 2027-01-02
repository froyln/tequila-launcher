#!/usr/bin/env bash
# Builds the launcher for the system it runs on and puts packages in dist/.
set -euo pipefail
cd "$(dirname "$0")/.."

name=tequila-launcher
version=$(sed -n 's|^const Version = "\(.*\)"|\1|p' internal/web/web.go)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
rm -rf dist
mkdir dist

# A CurseForge key that was issued to Tequila may be built in. It is never printed.
key=${CURSEFORGE_KEY:+-X github.com/froyln/tequila-launcher/internal/curseforge.BuildKey=$CURSEFORGE_KEY}

build() { go build -trimpath -ldflags "-s -w $1 $key" -o "$2" ./cmd/$name; }

# The licences of everything that ends up in the program ask to come along.
licenses=$work/licenses.txt
{
	echo "Tequila is under the GNU GPL 3.0. It contains the following."
	for module in $(go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/$name | sort -u); do
		printf '\n\n==== %s\n\n' "$module"
		cat "$(go list -m -f '{{.Dir}}' "$module")/LICENSE"
	done
	printf '\n\n==== Go\n\n'
	cat "$(go env GOROOT)/LICENSE" 2>/dev/null || echo "https://go.dev/LICENSE" # some distributions keep it elsewhere
	printf '\n\n==== Fonts\n\n'
	cat internal/ui/fonts/OFL.txt
} >"$licenses"

# The portable ones come with the folder that makes them keep everything beside
# the program. It is not empty, as some programs leave empty folders out.
portable=$work/Tequila
mkdir -p "$portable/tequila-data"
cp LICENSE "$licenses" "$portable/"
echo "Tequila keeps your instances, mods and settings in this folder. Move it together with the program." >"$portable/tequila-data/README.txt"

case "$(uname -s)" in
Linux)
	arch=$(go env GOARCH)
	root=$work/$name
	mkdir -p "$root"/{bin,share/applications,share/icons/hicolor/scalable/apps,share/doc/$name}
	build "" "$root/bin/$name"
	cp LICENSE "$root/share/doc/$name/copyright"
	cp "$licenses" "$root/share/doc/$name/"
	cp packaging/$name.desktop "$root/share/applications/"
	cp packaging/icon.svg "$root/share/icons/hicolor/scalable/apps/$name.svg"
	tar czf "dist/$name-$version-linux-$arch.tar.gz" --owner=0 --group=0 -C "$work" $name

	cp "$root/bin/$name" "$portable/"
	tar czf "dist/$name-$version-linux-$arch-portable.tar.gz" --owner=0 --group=0 -C "$work" Tequila

	if command -v dpkg-deb >/dev/null; then
		mkdir -p "$work/deb/DEBIAN"
		cp -r "$root" "$work/deb/usr"
		cat >"$work/deb/DEBIAN/control" <<-END
			Package: $name
			Version: $version
			Architecture: $arch
			Section: games
			Priority: optional
			Maintainer: froyln <froyln@users.noreply.github.com>
			Homepage: https://github.com/froyln/tequila-launcher
			Installed-Size: $(du -sk "$root" | cut -f1)
			Depends: libc6 (>= 2.34), libegl1, libgles2, libwayland-client0, libwayland-cursor0, libwayland-egl1, libx11-6, libx11-xcb1, libxcursor1, libxfixes3, libxkbcommon0, libxkbcommon-x11-0
			Description: Fast, lightweight Minecraft launcher
			 Keeps instances of Minecraft: Java Edition apart, each with its own mods,
			 modpacks, worlds and settings.
		END
		dpkg-deb --root-owner-group --build "$work/deb" "dist/${name}_${version}_$arch.deb"
	fi
	;;
Darwin)
	app=$work/Tequila.app
	mkdir -p "$app/Contents/"{MacOS,Resources} "$work/icon.iconset"
	build "" "$app/Contents/MacOS/$name"
	sed "s/VERSION/$version/" packaging/Info.plist >"$app/Contents/Info.plist"
	cp LICENSE "$licenses" "$app/Contents/Resources/"
	for size in 16 32 128 256 512; do
		sips -z $size $size packaging/icon-macos.png --out "$work/icon.iconset/icon_${size}x$size.png" >/dev/null
		sips -z $((size * 2)) $((size * 2)) packaging/icon-macos.png --out "$work/icon.iconset/icon_${size}x$size@2x.png" >/dev/null
	done
	iconutil -c icns "$work/icon.iconset" -o "$app/Contents/Resources/icon.icns"
	codesign --force --sign - "$app" # without an account, but Apple chips refuse programs without any
	codesign --verify --strict "$app"
	ditto -c -k --keepParent "$app" "dist/Tequila-$version-macos-$(go env GOARCH).zip"
	;;
*) # Windows, in Git Bash
	resource=cmd/$name/resource_windows_amd64.syso
	sed "s/VERSION_COMMAS/${version//./,},0/; s/VERSION_TEXT/\"$version\"/" packaging/windows.rc >packaging/resource.rc
	(cd packaging && windres -O coff -i resource.rc -o "../$resource")
	build "-H windowsgui" "dist/Tequila-$version-windows-$(go env GOARCH).exe"
	cp "$licenses" "dist/Tequila-$version-windows-licenses.txt"
	cp "dist/Tequila-$version-windows-$(go env GOARCH).exe" "$portable/Tequila.exe"
	# The tar of Windows, as Compress-Archive writes names that others cannot read.
	"$(cygpath -S)/tar.exe" -a -cf "dist/Tequila-$version-windows-$(go env GOARCH)-portable.zip" -C "$(cygpath -w "$work")" Tequila
	rm "$resource" packaging/resource.rc
	;;
esac
ls -l dist
