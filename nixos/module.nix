{
  config,
  pkgs,
  lib,
  ...
}:
let
  cfg = config.services.gothreads;
  pkg = cfg.package;

  environment = lib.mkMerge [
    {
      GOTHREADS_WEBSERVER_HOST = cfg.host;
      GOTHREADS_WEBSERVER_PORT = toString cfg.port;
      GOTHREADS_ENVIRONMENT = cfg.appEnvironment;
      GOTHREADS_LOG_LEVEL = cfg.logLevel;
      GOTHREADS_OAUTH_ISSUER_URL = cfg.oauth.issuerUrl;
      GOTHREADS_OAUTH_CLIENT_ID = cfg.oauth.clientId;
      GOTHREADS_OAUTH_PROVIDER = cfg.oauth.provider;
    }
    (lib.mkIf (cfg.database.url != null) {
      GOTHREADS_DB_DATABASE_URL = cfg.database.url;
    })
    (lib.mkIf cfg.database.createLocally {
      GOTHREADS_DB_DATABASE_URL = "postgres:///gothreads?host=/run/postgresql";
    })
    (lib.mkIf (cfg.extraEnvironment != { }) cfg.extraEnvironment)
  ];

  commonServiceConfig = {
    Type = "simple";
    Restart = "on-failure";
    RestartSec = "5s";

    User = cfg.user;
    Group = cfg.group;

    WorkingDirectory = "/var/lib/gothreads";

    CapabilityBoundingSet = "";
    NoNewPrivileges = true;
    PrivateUsers = true;
    PrivateTmp = true;
    PrivateDevices = true;
    PrivateMounts = true;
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
      "AF_INET"
      "AF_INET6"
      "AF_UNIX"
    ];
    RestrictNamespaces = true;
    RestrictRealtime = true;
    RestrictSUIDSGID = true;
    UMask = "0077";
  };
in
{
  options.services.gothreads = {
    enable = lib.mkEnableOption "GoThreads - A privacy-first self-hosted digital wardrobe manager";

    package = lib.mkPackageOption pkgs "gothreads" { };

    migrationsDir = lib.mkOption {
      type = lib.types.path;
      default = "${pkg}/migrations";
      defaultText = lib.literalExpression "\${package}/migrations";
      description = "Path to the database migrations directory.";
    };

    host = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1";
      description = "The host address to bind the web server to.";
    };

    port = lib.mkOption {
      type = lib.types.port;
      default = 8567;
      description = "The port to bind the web server to.";
    };

    appEnvironment = lib.mkOption {
      type = lib.types.enum [
        "development"
        "staging"
        "production"
      ];
      default = "production";
      description = "The application environment.";
    };

    logLevel = lib.mkOption {
      type = lib.types.enum [
        "debug"
        "info"
        "warn"
        "error"
      ];
      default = "info";
      description = "Log level for the application.";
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
      example = "/run/secrets/gothreads/env";
      description = ''
        Path to a file containing secret environment variables.
        This file should contain:
        - GOTHREADS_OAUTH_CLIENT_SECRET

        Optionally (for external databases with passwords):
        - GOTHREADS_DB_DATABASE_URL (if it contains a password)

        The file is not added to the Nix store.
      '';
    };

    extraEnvironment = lib.mkOption {
      type = lib.types.attrsOf lib.types.str;
      default = { };
      description = "Extra environment variables to pass to the service.";
    };

    database = {
      createLocally = lib.mkOption {
        type = lib.types.bool;
        default = false;
        description = ''
          Configure local PostgreSQL database server for GoThreads.
          Uses Unix socket authentication at /run/postgresql.
        '';
      };

      url = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        description = ''
          The PostgreSQL database URL.
          If database.createLocally is true, this is automatically set to use Unix sockets.
        '';
        example = "postgres://user:password@localhost:5432/gothreads";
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

    openFirewall = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Whether to open the port in the firewall.";
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion = cfg.database.createLocally -> cfg.database.url == null;
        message = "database.url must be null when database.createLocally is true";
      }
      {
        assertion = !cfg.database.createLocally -> cfg.database.url != null;
        message = "database.url must be set when database.createLocally is false";
      }
    ];

    users.users = lib.mkIf (cfg.user == "gothreads") {
      gothreads = {
        isSystemUser = true;
        inherit (cfg) group;
        home = "/var/lib/gothreads";
      };
    };

    users.groups = lib.mkIf (cfg.group == "gothreads") {
      gothreads = { };
    };

    networking.firewall.allowedTCPPorts = lib.mkIf cfg.openFirewall [ cfg.port ];

    services.postgresql = lib.mkIf cfg.database.createLocally {
      enable = true;
      ensureDatabases = [ "gothreads" ];
      ensureUsers = [
        {
          name = cfg.user;
          ensureDBOwnership = true;
        }
      ];
    };

    systemd.services.gothreads = {
      description = "GoThreads - Digital wardrobe manager";
      wantedBy = [ "multi-user.target" ];
      after = [
        "network.target"
      ]
      ++ lib.optionals cfg.database.createLocally [ "postgresql.service" ];
      requires = lib.optionals cfg.database.createLocally [ "postgresql.service" ];

      serviceConfig = commonServiceConfig // {
        ExecStart = lib.getExe pkg;
        StateDirectory = "gothreads";
        RuntimeDirectory = "gothreads";

        EnvironmentFile = lib.mkIf (cfg.secretsFile != null) cfg.secretsFile;

        BindReadOnlyPaths = [
          "${pkgs.cacert}/etc/ssl/certs/ca-bundle.crt:/etc/ssl/certs/ca-certificates.crt"
          builtins.storeDir
          "-/etc/resolv.conf"
          "-/etc/nsswitch.conf"
          "-/etc/hosts"
          "-/etc/localtime"
        ]
        ++ lib.optionals cfg.database.createLocally [
          "/run/postgresql"
        ];
      };

      environment = environment;

      path = [ pkgs.goose ];

      preStart = ''
        if [ -d "${cfg.migrationsDir}" ]; then
          echo "Running database migrations..."
          ${pkgs.goose}/bin/goose -dir "${toString cfg.migrationsDir}" postgres "$GOTHREADS_DB_DATABASE_URL" up
        else
          echo "No migrations directory found, skipping migrations"
        fi
      '';
    };
  };
}
