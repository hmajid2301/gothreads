{
  config,
  pkgs,
  lib,
  ...
}:

let
  cfg = config.services.gothreads;
  stateDir = "/var/lib/gothreads";
  demoUser = "gothreads_demo";
  demoStateDir = "/var/lib/gothreads-demo";

  mkService =
    {
      description,
      user,
      group,
      stateDirName,
      port,
      dbName,
      bucket,
      secretsFile,
      environment,
    }:
    {
      inherit description;
      requires =
        lib.optional cfg.database.createLocally "postgresql.target"
        ++ lib.optional cfg.ai.ollama "ollama.service";
      after =
        lib.optional cfg.database.createLocally "postgresql.target"
        ++ lib.optional cfg.ai.ollama "ollama.service";

      serviceConfig = {
        ExecStart = "${if cfg.dev then pkgs.gothreads-dev else cfg.package}/bin/gothreads";
        EnvironmentFile = lib.mkIf (secretsFile != null) secretsFile;
        Restart = "on-failure";
        RestartSec = "5s";

        User = user;
        Group = group;
        StateDirectory = stateDirName;
        WorkingDirectory = "/var/lib/${stateDirName}";

        BindReadOnlyPaths = [
          "${config.security.pki.caBundle}:/etc/ssl/certs/ca-certificates.crt"
          builtins.storeDir
          "-/etc/resolv.conf"
          "-/etc/nsswitch.conf"
          "-/etc/hosts"
          "-/etc/localtime"
        ]
        ++ lib.optional cfg.database.createLocally "/run/postgresql";

        CapabilityBoundingSet = "";
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        NoNewPrivileges = true;
        PrivateDevices = true;
        PrivateUsers = true;
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHome = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectProc = "invisible";
        ProtectSystem = "strict";
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_INET"
          "AF_INET6"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged"
        ];
        UMask = "0066";
      };

      environment = {
        GOTHREADS_SERVER_PORT = toString port;
        GOTHREADS_SERVER_HOST = cfg.address;
        GOTHREADS_CONFIG = "/var/lib/${stateDirName}/config.yaml";
        GOTHREADS_OAUTH_ISSUER_URL = cfg.oauth.issuerUrl;
        GOTHREADS_OAUTH_CLIENT_ID = cfg.oauth.clientId;
        GOTHREADS_OAUTH_PROVIDER = cfg.oauth.provider;
        GOTHREADS_AI_BASE_URL = "http://localhost:11434";
        GOTHREADS_AI_VISION_MODEL = "llava:13b";
        GOTHREADS_AI_TEXT_MODEL = "llama3.2:3b";
        GOTHREADS_REMBG_URL = "http://localhost:5000";
      }
      // lib.optionalAttrs cfg.database.createLocally {
        GOTHREADS_DB_HOST = "/run/postgresql";
        GOTHREADS_DB_USER = user;
        GOTHREADS_DB_NAME = dbName;
        GOTHREADS_DB_SSL_MODE = "disable";
      }
      // lib.optionalAttrs (cfg.s3.endpoint != "") {
        GOTHREADS_S3_ENDPOINT = cfg.s3.endpoint;
        GOTHREADS_S3_PUBLIC_URL = cfg.s3.endpoint;
        GOTHREADS_S3_BUCKET = bucket;
        GOTHREADS_S3_REGION = cfg.s3.region;
      }
      // lib.optionalAttrs (cfg.s3.accessKey != "") {
        GOTHREADS_S3_ACCESS_KEY = cfg.s3.accessKey;
      }
      // (lib.mapAttrs (_: toString) environment);

      wantedBy = [ "multi-user.target" ];
    };
in
{
  meta.maintainers = with lib.maintainers; [ ];

  options.services.gothreads = {
    enable = lib.mkEnableOption "GoThreads, a privacy-first self-hosted digital wardrobe manager";

    package = lib.mkPackageOption pkgs "gothreads" { };

    dev = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Use development build with live reload (air).";
    };

    address = lib.mkOption {
      type = lib.types.str;
      default = "localhost";
      description = "Web interface address.";
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 8556;
      description = "Web interface port.";
    };

    openFirewall = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Open the firewall for the GoThreads port.";
    };

    user = lib.mkOption {
      type = lib.types.str;
      default = "gothreads";
      description = "User account under which GoThreads runs.";
    };

    group = lib.mkOption {
      type = lib.types.str;
      default = "gothreads";
      description = "Group under which GoThreads runs.";
    };

    secretsFile = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      description = "Path to a file containing secret environment variables (e.g. JWT_SECRET).";
    };

    extraConfig = lib.mkOption {
      type = lib.types.attrs;
      default = { };
      description = ''
        Extra environment variables for GoThreads.

        Common options:
        - GOTHREADS_OAUTH_CLIENT_SECRET: OAuth client secret
        - GOTHREADS_S3_SECRET_KEY: S3 secret key
        - GOTHREADS_AI_BASE_URL: AI API base URL (default: http://localhost:11434)
        - GOTHREADS_AI_VISION_MODEL: Vision model name (default: llava:13b)
        - GOTHREADS_AI_TEXT_MODEL: Text model name (default: llama3.2:3b)
        - GOTHREADS_REMBG_URL: Rembg service URL (default: http://localhost:5000)
      '';
      example = {
        GOTHREADS_OAUTH_CLIENT_SECRET = "secret";
        GOTHREADS_S3_SECRET_KEY = "secret";
      };
    };

    oauth = {
      issuerUrl = lib.mkOption {
        type = lib.types.str;
        description = "OAuth issuer URL.";
        example = "https://auth.example.com/application/o/gothreads/";
      };

      clientId = lib.mkOption {
        type = lib.types.str;
        description = "OAuth client ID.";
      };

      provider = lib.mkOption {
        type = lib.types.str;
        default = "authentik";
        description = "OAuth provider name.";
      };
    };

    s3 = {
      endpoint = lib.mkOption {
        type = lib.types.str;
        default = "";
        description = "S3-compatible storage endpoint.";
        example = "https://s3.example.com";
      };

      bucket = lib.mkOption {
        type = lib.types.str;
        default = "gothreads";
        description = "S3 bucket name.";
      };

      region = lib.mkOption {
        type = lib.types.str;
        default = "us-east-1";
        description = "S3 region.";
      };

      accessKey = lib.mkOption {
        type = lib.types.str;
        default = "";
        description = "S3 access key.";
      };
    };

    demo = {
      enable = lib.mkEnableOption "a separate GoThreads demo instance with its own database and bucket";

      port = lib.mkOption {
        type = lib.types.port;
        default = 8568;
        description = "Demo instance web interface port.";
      };

      secretsFile = lib.mkOption {
        type = lib.types.nullOr lib.types.path;
        default = null;
        description = "Secret environment file for the demo instance. Kept separate from the main secretsFile so it cannot override demo isolation settings.";
      };

      extraConfig = lib.mkOption {
        type = lib.types.attrs;
        default = { };
        description = "Extra environment variables for the demo instance.";
      };

      s3.bucket = lib.mkOption {
        type = lib.types.str;
        default = "gothreads-demo";
        description = "S3 bucket for the demo instance.";
      };
    };

    database.createLocally = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Configure local PostgreSQL database for GoThreads.";
    };

    ai = {
      ollama = lib.mkOption {
        type = lib.types.bool;
        default = false;
        description = "Enable local Ollama service for AI features.";
      };

      rembg = lib.mkOption {
        type = lib.types.bool;
        default = false;
        description = "Enable local Rembg service for background removal.";
      };

      acceleration = lib.mkOption {
        type = lib.types.nullOr (
          lib.types.enum [
            "cuda"
            "rocm"
          ]
        );
        default = null;
        description = "GPU acceleration for AI services.";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    users.users = lib.mkMerge [
      (lib.mkIf (cfg.user == "gothreads") {
        gothreads = {
          inherit (cfg) group;
          isSystemUser = true;
          home = stateDir;
        };
      })
      (lib.mkIf cfg.demo.enable {
        ${demoUser} = {
          group = demoUser;
          isSystemUser = true;
          home = demoStateDir;
        };
      })
    ];

    users.groups = lib.mkMerge [
      (lib.mkIf (cfg.group == "gothreads") { gothreads = { }; })
      (lib.mkIf cfg.demo.enable { ${demoUser} = { }; })
    ];

    systemd.services = {
      gothreads =
        mkService {
          description = "GoThreads Digital Wardrobe Manager";
          inherit (cfg)
            user
            group
            secretsFile
            port
            ;
          stateDirName = "gothreads";
          dbName = "gothreads";
          inherit (cfg.s3) bucket;
          environment = cfg.extraConfig;
        }
        // {
          preStart = ''
            if [ ! -f ${stateDir}/config.yaml ]; then
              cat > ${stateDir}/config.yaml << 'EOF'
            server:
              port: ${toString cfg.port}
              host: ${cfg.address}

            ai:
              base_url: http://localhost:11434
              vision_model: llava:13b
              text_model: llama3.2:3b

            rembg:
              url: http://localhost:5000

            storage:
              s3:
                enabled: false
                endpoint: http://localhost:9000
                bucket: gothreads

            weather:
              location: London
              unit: celsius
            EOF
            fi
          '';
        };

      gothreads-demo = lib.mkIf cfg.demo.enable (mkService {
        description = "GoThreads Demo Instance";
        user = demoUser;
        group = demoUser;
        stateDirName = "gothreads-demo";
        inherit (cfg.demo) port secretsFile;
        dbName = demoUser;
        inherit (cfg.demo.s3) bucket;
        environment = {
          GOTHREADS_ENVIRONMENT = "demo";
          GOTHREADS_DEMO_ENABLED = "true";
        }
        // cfg.demo.extraConfig;
      });

      postgresql-setup.script = lib.mkIf (cfg.database.createLocally && cfg.demo.enable) (
        lib.mkAfter ''
          psql -d postgres -v ON_ERROR_STOP=1 <<'EOF'
          DO $$
          BEGIN
              IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'gothreads_app_user') THEN
                  CREATE ROLE gothreads_app_user;
              END IF;
          END
          $$;
          GRANT gothreads_app_user TO gothreads WITH ADMIN OPTION;
          GRANT gothreads_app_user TO ${demoUser} WITH ADMIN OPTION;
          REVOKE CONNECT ON DATABASE gothreads FROM PUBLIC;
          REVOKE CONNECT ON DATABASE ${demoUser} FROM PUBLIC;
          EOF
        ''
      );
    };

    services.postgresql = lib.mkIf cfg.database.createLocally {
      enable = true;
      ensureDatabases = [ "gothreads" ] ++ lib.optional cfg.demo.enable demoUser;
      ensureUsers = [
        {
          name = "gothreads";
          ensureDBOwnership = true;
          ensureClauses.createRole = true;
        }
      ]
      ++ lib.optional cfg.demo.enable {
        name = demoUser;
        ensureDBOwnership = true;
      };
    };

    services.ollama = lib.mkIf cfg.ai.ollama {
      enable = true;
      acceleration = cfg.ai.acceleration;
    };

    virtualisation.oci-containers.containers.rembg = lib.mkIf cfg.ai.rembg {
      image = "danielgatis/rembg:latest";
      ports = [ "5000:5000" ];
      cmd = [
        "p"
        "--host"
        "0.0.0.0"
        "--port"
        "5000"
      ];
    };

    networking.firewall.allowedTCPPorts = lib.mkIf cfg.openFirewall (
      [ cfg.port ] ++ lib.optional cfg.demo.enable cfg.demo.port
    );
  };
}
