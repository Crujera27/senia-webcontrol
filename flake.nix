{
  description = "Senia Web Control";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
    gomod2nix.url = "github:nix-community/gomod2nix";
  };

  outputs = { self, nixpkgs, flake-utils, gomod2nix }:
    let
      serverUrl = builtins.getEnv "SERVER_URL";
      defaultServerUrl = "http://127.0.0.1:8080";
      actualServerUrl = if serverUrl == "" then defaultServerUrl else serverUrl;
    in
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs {
          inherit system;
          overlays = [ gomod2nix.overlays.default ];
        };
        lib = nixpkgs.lib;
        
        # Ego template generator
        ego = pkgs.buildGoModule {
          pname = "ego";
          version = "0.4.3";
          src = pkgs.fetchFromGitHub {
            owner = "benbjohnson";
            repo = "ego";
            rev = "v0.4.3";
            sha256 = "sha256-BSFQZwJUZ2M77eMNaH8otWJ0+XmA4rV2EVJysdgk9KI=";
          };
          vendorHash = null;
          subPackages = [ "cmd/ego" ];
        };
      in
      {
        packages = rec {
          # Build derivations
          server-build = pkgs.buildGoApplication {
            pname = "swc-server";
            version = "1.0.0";
            src = ./server;
            modules = ./server/gomod2nix.toml;
            subPackages = [ "cmd/server" ];
            buildInputs = with pkgs; [ pkg-config ];
            nativeBuildInputs = [ ego ];
            
            # Generate templates before building
            preBuild = ''
              echo "Generating ego templates..."
              cd internal/templates
              ${ego}/bin/ego
              cd ../..
            '';
          };

          runner-build = pkgs.buildGoApplication {
            pname = "swc-runner";
            version = "1.0.4";
            src = ./runner;
            modules = ./runner/gomod2nix.toml;
            subPackages = [ "cmd/runner" ];
            preBuild = "export CGO_ENABLED=0";
          };

          # Output packages with structured directories
          server = pkgs.runCommand "swc-server" {} ''
            mkdir -p $out/server
            mkdir -p $out/public
            cp ${server-build}/bin/server $out/server/
            cp -r ${./server/public}/* $out/public/
          '';

          runner = pkgs.runCommand "swc-runner" {} ''
            mkdir -p $out/runner
            cp ${runner-build}/bin/runner $out/runner/
          '';

          # Use existing certificates from ./certificates directory
          certificates = pkgs.runCommand "swc-certificates" {
            src = ./certificates;
          } ''
            mkdir -p $out
            cp $src/swc-root-ca.key $out/swc-root-ca.key
            cp $src/swc-root-ca.crt $out/swc-root-ca.crt
            chmod 600 $out/swc-root-ca.key
            chmod 644 $out/swc-root-ca.crt
          '';

          # Debian package build derivation
          debian-package-build = serverUrl:
          let
            runnerSrc = ./runner;
          in
          pkgs.runCommand "senia-web-control.deb" { 
            buildInputs = [ pkgs.dpkg pkgs.coreutils pkgs.go ];
            SERVER_URL = serverUrl;
            inherit runnerSrc;
          } ''
            workdir=$(mktemp -d)
            cd $workdir
            
            echo "Building Debian package with SERVER_URL: $SERVER_URL"
            
            # Copy and build senia-webcontrol
            cp -r ${./runner} runner-src
            cd runner-src
            export GOPATH=$workdir/go
            export CGO_ENABLED=0
            go build -o /tmp/senia-webcontrol ./cmd/senia-webcontrol
            cd $workdir
            
            # Create package structure from scratch
            mkdir -p pkg/DEBIAN
            mkdir -p pkg/opt/swc-runner
            mkdir -p pkg/usr/share/swc
            mkdir -p pkg/etc/swc-runner/certs
            mkdir -p pkg/etc/firefox/policies
            mkdir -p pkg/etc/chromium/policies/managed
            mkdir -p pkg/etc/opt/chrome/policies/managed
            mkdir -p pkg/etc/systemd/system
            mkdir -p pkg/usr/bin
            mkdir -p pkg/usr/share/chromium/extensions
            mkdir -p pkg/usr/share/google-chrome/extensions
            mkdir -p pkg/usr/lib/systemd/resolved.conf.d
            mkdir -p pkg/etc/dnsmasq.d
            mkdir -p pkg/var/lib/swc
            mkdir -p pkg/etc/NetworkManager/conf.d
            mkdir -p pkg/etc/sudoers.d
            
            cp ${./debian-package}/DEBIAN/control pkg/DEBIAN/

            cp ${./debian-package}/DEBIAN/postinst pkg/DEBIAN/

            cp ${./debian-package}/DEBIAN/postrm pkg/DEBIAN/

            cp ${./debian-package}/DEBIAN/prerm pkg/DEBIAN/

            chmod +x pkg/DEBIAN/postinst
            chmod +x pkg/DEBIAN/postrm
            chmod +x pkg/DEBIAN/prerm
            
            cp ${./debian-package}/etc/firefox/policies/policies.json pkg/etc/firefox/policies/
            cp ${./debian-package}/etc/sudoers.d/swc-dnsmasq pkg/etc/sudoers.d/swc-dnsmasq
            cp ${./debian-package}/etc/sudoers.d/senia-webcontrol pkg/etc/sudoers.d/senia-webcontrol
            chmod 440 pkg/etc/sudoers.d/swc-dnsmasq
            chmod 440 pkg/etc/sudoers.d/senia-webcontrol
            cp ${./debian-package}/etc/opt/chrome/policies/managed/extension_policy.json pkg/etc/chromium/policies/managed/extension_policy.json
            cp ${./debian-package}/etc/opt/chrome/policies/managed/extension_policy.json pkg/etc/opt/chrome/policies/managed/
            
            cp ${./debian-package}/etc/systemd/system/swc.service pkg/etc/systemd/system/
            cp ${./debian-package}/etc/NetworkManager/conf.d/99-ignore-dhcp-dns.conf pkg/etc/NetworkManager/conf.d/
            cp ${./debian-package}/usr/lib/systemd/resolved.conf.d/20-use-dnsmasq.conf pkg/usr/lib/systemd/resolved.conf.d/
            cp ${./debian-package}/etc/dnsmasq.d/10-upstream-dns.conf pkg/etc/dnsmasq.d/
            cp ${./debian-package}/etc/dnsmasq.d/20-blocked-domains.conf pkg/etc/dnsmasq.d/
            cp ${./debian-package}/etc/dnsmasq.d/30-ipv6-disable.conf pkg/etc/dnsmasq.d/

            cp ${runner}/runner/runner pkg/usr/bin/swc
            
            # Build senia-webcontrol (teacher panel access)
            mkdir -p runner-build-src
            cp -r $runnerSrc/* runner-build-src/
            chmod -R u+w runner-build-src/
            cd runner-build-src
            CGO_ENABLED=0 go build -o /tmp/senia-webcontrol ./cmd/senia-webcontrol
            CGO_ENABLED=0 go build -o /tmp/senia-webcontrol-admin ./cmd/senia-webcontrol-admin
            cd $workdir
            cp /tmp/senia-webcontrol pkg/usr/bin/senia-webcontrol
            cp /tmp/senia-webcontrol-admin pkg/usr/bin/senia-webcontrol-admin
            
            cp ${./debian-package}/usr/share/chromium/extensions/mflhojfepombdbeolpnhipeoaihokafh.json pkg/usr/share/chromium/extensions/
            cp ${./debian-package}/usr/share/google-chrome/extensions/mflhojfepombdbeolpnhipeoaihokafh.json pkg/usr/share/google-chrome/extensions/
            
            # DNS configuration files
            mkdir -p pkg/usr/lib/systemd/resolved.conf.d
            mkdir -p pkg/etc/dnsmasq.d
            mkdir -p pkg/var/lib/swc
            mkdir -p pkg/etc/ssl/certs/swc
            mkdir -p pkg/usr/local/share/ca-certificates/swc
            mkdir -p pkg/usr/local/share/ca-certificates/firefox
            mkdir -p pkg/etc/NetworkManager/conf.d
            
            cp ${certificates}/swc-root-ca.crt pkg/etc/ssl/certs/swc/
            cp ${certificates}/swc-root-ca.crt pkg/usr/local/share/ca-certificates/swc/
            cp ${certificates}/swc-root-ca.crt pkg/usr/local/share/ca-certificates/firefox/


            mkdir -p pkg/etc/swc
            cat > pkg/etc/swc/runner.conf << EOF
# Senia Web Control Runner Configuration
# Edit this file to configure the server URL
SERVER_URL=$SERVER_URL
EOF
            
            cp ${runner-build}/bin/runner pkg/opt/swc-runner/
            
            # Install CA certificate (server generates its own certs dynamically)
            cp ${certificates}/swc-root-ca.crt pkg/usr/share/swc/
            
            SERVER_URL="$SERVER_URL" dpkg-deb --build pkg $out
          '';

          debian-package = pkgs.runCommand "senia-debian" {} ''
            mkdir -p $out/debian
            cp ${debian-package-build actualServerUrl} $out/debian/senia-web-control.deb
          '';

          all = pkgs.runCommand "senia-artifacts" {} ''
            mkdir -p $out/results

            mkdir -p $out/results/server
            cp ${server-build}/bin/server $out/results/server/

            mkdir -p $out/results/runner
            cp ${runner-build}/bin/runner $out/results/runner/

            mkdir -p $out/results/debian
            cp ${debian-package}/senia-web-control.deb $out/results/debian/
          '';

          server-docker = pkgs.dockerTools.buildImage {
            name = "swc-server";
            tag = "1.0.0";
            
            fromImage = pkgs.dockerTools.pullImage {
              imageName = "mariadb";
              imageDigest = "sha256:abc123";
              sha256 = "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
            };
            
            contents = with pkgs; [ 
              server-build
              cacert
            ];
            
            config = {
              Entrypoint = [ "${server-build}/bin/server" ];
              ExposedPorts."8080/tcp" = {};
            };
          };

          runner-docker = pkgs.dockerTools.buildImage {
            name = "swc-runner";
            tag = "1.0.0";
            
            fromImage = null;
            
            contents = with pkgs; [ 
              runner-build
              cacert
              dnsmasq
              openssl
              curl
            ];
            
            config = {
              Entrypoint = [ "${runner-build}/bin/runner" ];
            };
          };

          server-docker-tar = pkgs.runCommand "swc-server.tar.gz" {} ''
            ${pkgs.dockerTools.streamLayeredImage {
              name = "swc-server";
              tag = "1.0.0";
              contents = with pkgs; [ 
                server-build
                cacert
              ];
              config = {
                Entrypoint = [ "${server-build}/bin/server" ];
                ExposedPorts."8080/tcp" = {};
              };
            }} | ${pkgs.gzip}/bin/gzip > $out
          '';

          runner-docker-tar = pkgs.runCommand "swc-runner.tar.gz" {} ''
            ${pkgs.dockerTools.streamLayeredImage {
              name = "swc-runner";
              tag = "1.0.0";
              contents = with pkgs; [ 
                runner-build
                cacert
                dnsmasq
                openssl
                curl
              ];
              config = {
                Entrypoint = [ "${runner-build}/bin/runner" ];
              };
            }} | ${pkgs.gzip}/bin/gzip > $out
          '';

          default = pkgs.runCommand "swc" {} ''
            mkdir -p $out/{server,runner,debian,docker}
            cp ${server-build}/bin/server $out/server/
            cp ${runner-build}/bin/runner $out/runner/
            cp ${debian-package-build actualServerUrl} $out/debian/senia-web-control.deb
            cp ${server-docker-tar} $out/docker/swc-server.tar.gz
            cp ${runner-docker-tar} $out/docker/swc-runner.tar.gz
            cp ${./docker-compose.yml} $out/docker/docker-compose.yml
          '';

          server-mariadb = pkgs.runCommand "server-mariadb" {} ''
            mkdir -p $out
            cp ${server-docker-tar} $out/swc-server.tar.gz
            cp ${./docker-compose.yml} $out/docker-compose.yml
          '';
        };

        devShells.server = pkgs.mkShell {
          buildInputs = with pkgs; [
            go
            gopls
            go-tools
            pkg-config
            mariadb
            git
            git-lfs
            jq
            curl
            nixpkgs-fmt
          ];
          
          shellHook = ''
            echo "Senia Server Development Environment"
            echo "Database: MariaDB on localhost:3306"
            export DB_HOST=localhost
            export DB_USER=root
            export DB_NAME=swc
          '';
        };

        devShells.runner = pkgs.mkShell {
          buildInputs = with pkgs; [
            go
            gopls
            go-tools
            pkg-config
            sqlite
            git
            git-lfs
            nixpkgs-fmt
          ];
          
          shellHook = ''
            echo "Senia Runner Development Environment"
            echo "Database: SQLite at /var/lib/swc-runner/hostnames.db"
          '';
        };

        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            go
            gopls
            go-tools
            pkg-config
            mariadb
            sqlite
            zip
            unzip
            dpkg
            docker
            docker-compose
            git
            git-lfs
            jq
            curl
            wget
            nixpkgs-fmt
          ];
          
          shellHook = ''
            echo "Senia Web Control Development Environment"
            echo "Available: server, runner, certificates, debian package"
            echo "Use 'nix develop .#server' or '.#runner' for specific environments"
          '';
        };
      });
}