# Flows in Git

An administrator can connect Tabularia to **a Git repository**. From then on, every
[publication of a flow](../capabilities/flows.md#draft-and-published-version) becomes **a
commit** of that flow's file in the repository: what runs is versioned where engineers keep
everything else, reviewed with the tools they already use, and diffed line by line.

Git is **optional** and off until it is configured. An installation without Git works exactly
as before.

## At a glance

| What | How |
|---|---|
| Which server | Any Git server reachable over **HTTPS**, with a **token** (an access token the server issues, used as the password) |
| How many repositories | One per installation |
| What goes in it | The **published version** of every flow, as the [export file](../capabilities/flows.md#export-and-import-a-flow): its settings and every object it uses named by kind, name and folder. **No secret**, no draft, no data, no connection |
| Where | `<folder>/<the flow's folders>/<the flow's name>.tabularia-flow.json`, under a folder of the repository (`tabularia` by default) |
| When | One commit per publication, within seconds. Its message is the publication's message; its author is the person who published; the committer is «Tabularia» |
| Who | Administrators configure it in **Administration → Git**; observers see its state. Publishing is unchanged |

## Setting it up

1. Create a repository (or choose one) and a token that may **read and write** it. Most servers
   take any user name with a token; if yours wants a particular one, write it in **User name**.
2. In **Administration → Git**, fill in the repository's **URL** (`https://…`), the **branch**
   (`main` by default; it is created by the first commit if the repository has none), the user
   name, the **token** and the **folder** Tabularia writes into.
3. **Check the connection**: it says whether the server answered, and at which commit the branch
   is.
4. Switch Git **on** and **Save**. A first commit writes every flow already published.

The token is kept encrypted, as connections' passwords are, and never shown again: leaving the
field empty keeps it. It never appears in a log or in the audit.

## What happens to the files

- **Publishing** a flow writes its file (a publication that changes nothing in the file makes no
  commit).
- **Renaming or moving** a flow moves its file at the flow's next publication: one commit removes
  the old path and writes the new one.
- **Moving a flow to the trash** removes its file; **restoring** it writes it again, if it was
  published.
- Two flows of one name in the same folder do not share a file: the second one's file carries its
  id, `<name> (<id>).tabularia-flow.json`.
- **Write every published flow now** makes one commit after which the folder holds **exactly**
  the published flows: files of flows no longer published, or put in that folder by hand, are
  removed. The folder is Tabularia's; the rest of the repository is never touched.
- Changing the repository, the branch or the folder writes every published flow to the new place;
  what was waiting for the old one is dropped, and the files already at the old place are left as
  they are.
- Each commit's message ends with the flow's name, its version and its file's path.

## When Git does not answer

A publication **never fails** because of Git. Its commit is queued with it, in the same
transaction, and written in order by the orchestrator. If the server cannot be reached, refuses
the token, or the branch moved meanwhile (the commits are then made again on its new tip), the
commits wait: **Administration → Git** shows how many wait and since when, the latest error, and
when they will be tried again (after 15 seconds, then longer each time, up to every 10 minutes).
**Try again** tries at once.

## Good to know

- The URL must begin with `https://` and hold no user name, token, query or fragment. A kept token
  is sent only to the server it was entered for: changing the URL to another server asks for it
  again.
- A test installation with its own Git server inside the cluster may allow `http://` with
  `GIT__ALLOW_HTTP=true` on the gateway and the orchestrator.
- The repository is a record: what is changed in it by hand is not read back by this
  installation. An installation that **follows a branch** (production taking the flows merged
  into `main`) is the next step ([spec](../specs/flow-git.md#the-fourth-step-next-an-installation-follows-a-branch)).
- The commits are written with a library built into Tabularia: the images need no `git` program.

## Related

- [Draft and published version](../capabilities/flows.md#draft-and-published-version)
- [Tests of a flow](../capabilities/flows.md#tests-of-a-flow)
- [Export and import a flow](../capabilities/flows.md#export-and-import-a-flow)
