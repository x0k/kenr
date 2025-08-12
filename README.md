# Kenr

A simple utility for canary deployments.

## Usage

```console
$ kenr --check.cmd=STRING --upd.cmd=STRING [flags]

Flags:
  -h, --help                       Show context-sensitive help.
  -v, --version                    Print version information and quit
      --check.cmd=STRING           A Go template for a command that is executed to determine the status of your application.

                                     The command is invoked in two cases:
                                     - Startup check: your application is running and ready to accept requests;
                                     - Health check: your application can handle the load after traffic switching.

                                     You can distinguish between these cases using the variable '.isStartupCheck'.
      --check.attempts=3           Number of retries (does not apply to startup checks)
      --check.delay=1s             Delay before repeating the command when an error occurs
      --check.interval=5s          Delay between command calls during health checks
      --check.timeout=10s          Command execution timeout
      --upd.cmd=STRING             A Go template for a command that is called to switch traffic.

                                     You should use the '.weightNew' and '.weightOld' variables when switching traffic if you have specified switching steps.
      --upd.attempts=3             Number of retries
      --upd.delay=1s               Delay before repeating the command when an error occurs
      --upd.timeout=10s            Command execution timeout
      --upd.steps=KEY=VALUE;...    Switching steps in the format 'percentage=duration;...' where:
                                     - percentage: an integer from 0 to 100 that determines the percentage of traffic that should go to your application at this step;
                                     - duration: the time during which the status of your application will be monitored for the specified amount of traffic.
      --startup-timeout=1m         The time it takes for your application to start up and process the startup check
```

## Chart

```mermaid
sequenceDiagram
    participant S as Script
    participant K as Kenr
    participant I as Infrastructure
    S->>I: Deploy a new version of the service
    create participant N as New version
    participant O as Old version
    I->>N: Instanciate
    S->>K: Run
    activate K
    K->>I: Health check
    I-->>K: Status
    alt Is success startup
        loop Migration steps
            K->>I: Shift traffic
            I-->>K: Status
            alt Successful traffic shift
                loop Step duration
                    K->>I: Health check
                    I-->>K: Status
                    opt Health check failed
                        K->>I: Shift traffic (rollback)
                        I-->>K: Status
                        opt Traffic shift rollback failed
                            K-->>S: ❌ Rollback failure
                        end
                        K-->>S: ❌ Health monitoring failure
                    end
                end
            else Unuccessful traffic shift
                K-->>S: ❌ Traffic shift failure
            end
        end
        K-->>S: ✅ Traffic migration success
    else Startup check timeout
        K-->>S: ❌ Startup failure
    end
    deactivate K
    alt Zero exit code
        S->>I: Destroy the old version
        destroy O
        I-xO: Destroy
    else Exit code - rollback failure
        S->>S: Notification to the admin for manual rollback
    else Other non zero exit code
        S->>I: Destroy the new version
        destroy N
        I-xN: Destroy
    end
```
