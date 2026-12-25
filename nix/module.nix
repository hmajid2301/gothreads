{
  config,
  pkgs,
  lib,
  ...
}:

let
  cfg = config.services.gothreads;
  stateDir = "/var/lib/gothreads";
in
{
  meta.maintainers = with lib.maintainers; [ ];

  options.services.gothreads = {
    enable = lib.mkEnableOption "GoThreads, a privacy-first self-hosted digital wardrobe manager";

    package = lib.mkPackageOption pkgs "gothreads" { };

    migrationsDir = lib.mkOption {
      type = lib.types.path;
      default = "${cfg.package}/migrations";
      defaultText = lib.literalExpression "\${package}/migrations";
      description = "Path to the database migrations directory.";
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

    otelEndpoint = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "http://localhost:4318/v1/metrics";
      description = "OTLP/HTTP metrics endpoint. Metrics are off when null.";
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
        - GOTHREADS_REMBG_MODEL: Rembg model name (default: u2net)
        - GOTHREADS_EMBED_BASE_URL: Ollama URL for visual search embeddings (default: disabled)
        - GOTHREADS_EMBED_MODEL: Vision embedding model (default: embeddinggemma-2:440m)
        - GOTHREADS_EMBED_DIMS: Embedding size (default: 256)
        - GOTHREADS_EMBED_SWEEP_INTERVAL: How often missing embeddings are backfilled (default: 1h)
        - GOTHREADS_PRODUCT_PAGE_WEB_BOT_KEY_PATH: path to a PKCS#8 Ed25519 PEM for Web Bot Auth (default: disabled). Place the key somewhere the hardened unit can read, e.g. /var/lib/gothreads/web-bot-auth.pem.
        - GOTHREADS_PRODUCT_PAGE_WEB_BOT_DIRECTORY_URL: public HTTPS URL of the signature directory (default: disabled)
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

      rembgPackage = lib.mkPackageOption pkgs "rembg" { };

      rembgPort = lib.mkOption {
        type = lib.types.port;
        default = 5000;
        description = "Port the local Rembg service listens on (bound to 127.0.0.1).";
      };

      rembgModel = lib.mkOption {
        type = lib.types.str;
        default = "u2net";
        description = "Rembg model used for background removal.";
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
    users.users = lib.mkIf (cfg.user == "gothreads") {
      gothreads = {
        inherit (cfg) group;
        isSystemUser = true;
        home = stateDir;
      };
    };

    users.groups = lib.mkIf (cfg.group == "gothreads") {
      gothreads = { };
    };

    systemd.services.gothreads = {
      description = "GoThreads Digital Wardrobe Manager";
      requires =
        lib.optional cfg.database.createLocally "postgresql.service"
        ++ lib.optional cfg.ai.ollama "ollama.service";
      after =
        lib.optional cfg.database.createLocally "postgresql.service"
        ++ lib.optional cfg.ai.ollama "ollama.service"
        ++ lib.optional cfg.ai.rembg "rembg.service";
      wants = lib.optional cfg.ai.rembg "rembg.service";

      serviceConfig = {
        ExecStart = "${cfg.package}/bin/gothreads";
        EnvironmentFile = lib.mkIf (cfg.secretsFile != null) cfg.secretsFile;
        Restart = "on-failure";
        RestartSec = "5s";

        User = cfg.user;
        Group = cfg.group;
        StateDirectory = "gothreads";
        WorkingDirectory = stateDir;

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
        GOTHREADS_SERVER_PORT = toString cfg.port;
        GOTHREADS_SERVER_HOST = cfg.address;
        GOTHREADS_CONFIG = "${stateDir}/config.yaml";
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
        GOTHREADS_DB_USER = cfg.user;
        GOTHREADS_DB_NAME = "gothreads";
        GOTHREADS_DB_SSL_MODE = "disable";
      }
      // lib.optionalAttrs (cfg.otelEndpoint != null) {
        GOTHREADS_OTEL_ENDPOINT = cfg.otelEndpoint;
      }
      // lib.optionalAttrs cfg.ai.ollama {
        GOTHREADS_AI_BASE_URL = "http://localhost:11434";
      }
      // lib.optionalAttrs cfg.ai.rembg {
        GOTHREADS_REMBG_URL = "http://127.0.0.1:${toString cfg.ai.rembgPort}";
        GOTHREADS_REMBG_MODEL = cfg.ai.rembgModel;
      }
      // lib.optionalAttrs (cfg.s3.endpoint != "") {
        GOTHREADS_S3_ENDPOINT = cfg.s3.endpoint;
        GOTHREADS_S3_PUBLIC_URL = cfg.s3.endpoint;
        GOTHREADS_S3_BUCKET = cfg.s3.bucket;
        GOTHREADS_S3_REGION = cfg.s3.region;
      }
      // lib.optionalAttrs (cfg.s3.accessKey != "") {
        GOTHREADS_S3_ACCESS_KEY = cfg.s3.accessKey;
      }
      // (lib.mapAttrs (_: toString) cfg.extraConfig);

      wantedBy = [ "multi-user.target" ];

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

        if [ -d "${cfg.migrationsDir}" ]; then
          echo "Running database migrations..."
          ${pkgs.goose}/bin/goose -dir "${cfg.migrationsDir}" postgres \
            "host=$GOTHREADS_DB_HOST user=$GOTHREADS_DB_USER dbname=$GOTHREADS_DB_NAME sslmode=$GOTHREADS_DB_SSL_MODE''${GOTHREADS_DB_PORT:+ port=$GOTHREADS_DB_PORT}''${GOTHREADS_DB_PASSWORD:+ password=$GOTHREADS_DB_PASSWORD}" up
        else
          echo "No migrations directory found, skipping migrations"
        fi
      '';
    };

    services.postgresql = lib.mkIf cfg.database.createLocally {
      enable = true;
      ensureDatabases = [ "gothreads" ];
      ensureUsers = [
        {
          name = "gothreads";
          ensureDBOwnership = true;
          ensureClauses.createRole = true;
        }
      ];
    };

    services.ollama = lib.mkIf cfg.ai.ollama {
      enable = true;
      acceleration = cfg.ai.acceleration;
    };

    systemd.services.rembg = lib.mkIf cfg.ai.rembg {
      description = "Rembg background removal service";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];

      environment = {
        U2NET_HOME = "/var/lib/rembg/models";
        NUMBA_CACHE_DIR = "/var/cache/rembg/numba";
        HOME = "/var/lib/rembg";
      };

      serviceConfig = {
        ExecStartPre = "${lib.getExe cfg.ai.rembgPackage} d ${cfg.ai.rembgModel}";
        ExecStart = "${lib.getExe cfg.ai.rembgPackage} s --host 127.0.0.1 --port ${toString cfg.ai.rembgPort} --no-ui";
        Restart = "on-failure";
        RestartSec = "5s";
        TimeoutStartSec = "10min";

        DynamicUser = true;
        StateDirectory = "rembg";
        CacheDirectory = "rembg";
        WorkingDirectory = "/var/lib/rembg";

        CapabilityBoundingSet = "";
        LockPersonality = true;
        NoNewPrivileges = true;
        PrivateDevices = true;
        PrivateTmp = true;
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
        UMask = "0077";
      };
    };

    networking.firewall.allowedTCPPorts = lib.mkIf cfg.openFirewall [ cfg.port ];
  };
}
