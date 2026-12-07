# Template: scripts/gen-spec.sh ('make gen-spec') fills in the version, the
# commit and the changelog. Do not build this file directly.
%global uuid gnome-restore@al-maisan.github.io
# Offline build with the vendored modules and the distro's Go. No -trimpath:
# the debugsource package needs the source paths.
%global goenv GOFLAGS=-mod=vendor GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0

Name:           gnome-restore
Version:        @VERSION@
Release:        1%{?dist}
Summary:        Put GNOME windows back where they were after login

# The binary links godbus (BSD-2-Clause).
License:        GPL-2.0-or-later AND BSD-2-Clause
URL:            https://github.com/al-maisan/gnome-restore
# The tagged tree plus the vendored modules, from scripts/src-tarball.sh.
Source0:        gnome-restore-%{version}.tar.gz

BuildRequires:  golang >= 1.26
BuildRequires:  systemd-rpm-macros
Requires:       gnome-shell >= 50

%description
gnome-restore saves where every window is (workspace, monitor, position,
size, maximized, fullscreen) and puts each window back after the next
login, including several windows of the same app. GNOME on Wayland has no
working session restore of its own.

A small GNOME Shell extension lists and moves the windows; a daemon,
running as a systemd user service, does the rest. The package ships both;
neither is enabled.

%prep
%autosetup
cp -p vendor/github.com/godbus/dbus/v5/LICENSE LICENSE.godbus

%build
# Build time = changelog date, so a rebuild gives the same binary.
build_time=$(date -u -d "@${SOURCE_DATE_EPOCH:?}" +%%Y-%%m-%%dT%%H:%%M:%%SZ)
%{goenv} go build -ldflags "-X main.version=v%{version} -X main.commit=@COMMIT@ -X main.buildTime=$build_time" \
    -o bin/gnome-restore ./cmd/gnome-restore

%check
%{goenv} go test ./...

%install
install -Dpm 0755 bin/gnome-restore %{buildroot}%{_bindir}/gnome-restore
install -Dpm 0644 -t %{buildroot}%{_datadir}/gnome-shell/extensions/%{uuid} extension/%{uuid}/*
install -d %{buildroot}%{_userunitdir}
sed 's|@BINDIR[@]|%{_bindir}|g' data/gnome-restore.service.in >%{buildroot}%{_userunitdir}/gnome-restore.service
chmod 644 %{buildroot}%{_userunitdir}/gnome-restore.service
install -Dpm 0644 -t %{buildroot}%{_docdir}/%{name} README.md
install -Dpm 0644 -t %{buildroot}%{_docdir}/%{name}/assets assets/*
install -Dpm 0644 -t %{buildroot}%{_docdir}/%{name}/docs docs/*.md
# The placeholders are spelled @VERSION[@] here, so gen-spec.sh leaves them alone.
man_date=$(date -u -d "@${SOURCE_DATE_EPOCH:?}" +%%Y-%%m-%%d)
install -d %{buildroot}%{_mandir}/man1
sed -e "s/@VERSION[@]/%{version}/g" -e "s/@DATE[@]/$man_date/g" gnome-restore.1 >%{buildroot}%{_mandir}/man1/gnome-restore.1

# Presets, not enable: Fedora's default preset leaves the unit disabled.
%post
%systemd_user_post gnome-restore.service

%preun
%systemd_user_preun gnome-restore.service

%postun
%systemd_user_postun gnome-restore.service

%files
%license LICENSE LICENSE.godbus
%{_bindir}/gnome-restore
%{_datadir}/gnome-shell/extensions/%{uuid}/
%{_userunitdir}/gnome-restore.service
%{_mandir}/man1/gnome-restore.1*
%{_docdir}/%{name}/

%changelog
@CHANGELOG@
