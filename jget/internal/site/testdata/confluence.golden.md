## Overview

This runbook covers one release. Read [Rollback](https://wiki.example.com/display/DOC/Rollback) first, download the [checklist](https://wiki.example.com/download/attachments/123456/checklist.pdf?version=2&modificationDate=1700000000000), and watch [the status page](https://status.example.com/).

![Release pipeline](https://wiki.example.com/download/attachments/123456/release.png)

> **Note**
>
> Freeze the branch before 18:00 UTC.

> **Never skip**
>
> Run the migration check twice.

## Steps

```java
public final class Release {
    static void main(String[] args) {
        System.out.println("go");
    }
}
```

```
make release
```

> **Owner**
>
> The platform team owns this runbook.

### Rollback in detail

Revert the tag, then redeploy the previous release.

## Owners

| Step    | Owner | Note     |
|---------|-------|----------|
| Release | Jane  | weekdays |
|         | Ivan  | weekends |

- [Checklist](https://wiki.example.com/display/DOC/Checklist)
- [Runbook history](https://wiki.example.com/spaces/DOC/pages/777777/Runbook+history)

Prepared from the Roadmap and the Diagram placeholder.

Create a new page when the runbook is missing.

## History

Version 7, edited by the platform team.
