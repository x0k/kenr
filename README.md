# Kenr

A simple utility for canary deployments.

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
