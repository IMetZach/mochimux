# Copyright (c) 2026 Zach
# SPDX-License-Identifier: MIT

Name:           mochimux
Version:        %{mochimux_version}
Release:        1%{?dist}
Summary:        Client/server terminal multiplexer
License:        MIT
URL:            https://github.com/IMetZach/mochimux
Source0:        %{name}-%{version}.tar.gz
BuildRequires:  golang
Requires:       glibc

# The published RPM is a static CGO_ENABLED=0 binary. Distro builds that
# compile from source must set GOTOOLCHAIN=local.

%description
MochiMux is a pure Go client/server terminal multiplexer. One binary owns
sessions, windows, panes, and ptys. Drawing goes through Daifuku. Part of
the NuriNet suite.

%prep
%setup -q

%build
export GOTOOLCHAIN=local
export CGO_ENABLED=0
make build

%install
rm -rf %{buildroot}
make install DESTDIR=%{buildroot} PREFIX=%{_prefix}

%files
%license LICENSE
%doc README.md
%{_bindir}/mochimux

%changelog
* Tue Dec 22 2026 Zach <mochimux@localhost> - %{mochimux_version}-1
- Packaging phase: static binary.
