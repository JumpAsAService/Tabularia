# Install on your computer

One program puts Tabularia on your computer. You download it, open it, and a page in your
browser does the rest with you. You do not need to know Docker or Kubernetes.

## What you need

- **16 GB of memory and 20 GB of free disk.** With 8 GB of memory it works, but large files are slow.
- **One of these systems:** Windows 10 22H2, Windows 11 23H2 or later; a Mac, Apple or Intel, with
  one of the last three versions of macOS; Debian, Ubuntu, Fedora, openSUSE or Arch.
- **Docker**, the program Tabularia works inside. If it is missing, the installer says so and helps
  you add it: nothing is installed before you accept.
- **About ten minutes**, almost all of them to download 1.4 GB. If Docker is not there yet, keep an
  hour free.

> [!NOTE]
> On Windows and on a Mac, Docker is Docker Desktop. It is free for personal use, for schools, for
> non-commercial open source projects and for companies with fewer than 250 employees and less than
> 10 million dollars of revenue. The others, and public bodies,
> [have to pay for it](https://www.docker.com/legal/docker-subscription-service-agreement).

## 1. Download it and open it

The files do not carry a signature that Windows or the Mac knows, so the first time both
of them stop you. Here is what they say, and what to press.

#### Windows

1. Download [`tabularia-installer-windows.exe`](https://github.com/JumpAsAService/Tabularia-easy-installer/releases/latest/download/tabularia-installer-windows.exe), 67 MB. If the browser holds the file back, open
   the menu next to it and choose **Keep**.
2. Open the file with a double click. Windows says «Windows protected your PC».
3. Press **More info**, then **Run anyway**.

If there is no «Run anyway», this computer opens only the programs it knows: ask your IT.

#### Linux

1. Download [`tabularia-installer-linux-amd64.tar.gz`](https://github.com/JumpAsAService/Tabularia-easy-installer/releases/latest/download/tabularia-installer-linux-amd64.tar.gz), 20 MB. If the computer has an ARM processor, the file is
   [`tabularia-installer-linux-arm64.tar.gz`](https://github.com/JumpAsAService/Tabularia-easy-installer/releases/latest/download/tabularia-installer-linux-arm64.tar.gz), 18 MB.
2. Open a terminal in the folder of the file, unpack it and start it:

   ```bash
   tar -xzf tabularia-installer-linux-amd64.tar.gz
   ./tabularia-installer
   ```

#### macOS

1. Download [`tabularia-installer-mac.zip`](https://github.com/JumpAsAService/Tabularia-easy-installer/releases/latest/download/tabularia-installer-mac.zip), 41 MB. Open it, then open the file that comes out.
2. The Mac says that it cannot verify `tabularia-installer.command`. Press **Done**, not «Move to Trash».
3. Open the Apple menu, **System Settings**, **Privacy & Security**, and go down to **Security**.
4. Press **Open Anyway** and give the password of the Mac. The button is there for about an hour: if
   you do not see it, open the file again first.

#### All systems

To be sure that a file is ours, compare it with
[`SHA256SUMS`](https://github.com/JumpAsAService/Tabularia-easy-installer/releases/latest/download/SHA256SUMS):
`Get-FileHash` in PowerShell, `sha256sum` on Linux, `shasum -a 256` on a Mac.

## 2. Follow the page

1. A window with a few lines opens, and a page in your browser. Leave the window open until the
   installation is over.
2. If Docker is missing, the page lists what it needs and goes on by itself as soon as Docker is ready.
   On Windows you may have to restart the computer: then open the installer again, and it goes on from
   where it was.
3. Give your e-mail, a password, and say whether you want the sample data. Say yes: it comes with a
   guided tour. The small and medium sizes are the ones for a personal computer. For the `massive` one, a
   billion rows, use a ClickHouse in the cloud or on a server: here the flows on it may stop for memory.
4. Press **Install**.

**Check:** the page shows the address of Tabularia and the button **Open Tabularia**. Save the address
among your favourites: on this computer it does not change.

After a restart of the computer, on Windows and on a Mac open Docker Desktop and give it a couple of
minutes. On Linux Tabularia comes back by itself.

If you added ClickHouse and a flow stops with «memory limit exceeded», give it more memory: open the
installer, **For your IT**, **Add a component**. Docker must have that memory: on Windows and on a Mac its
own limit comes first.

## 3. Share it with your colleagues

Tabularia opens on your computer only, until you say otherwise.

1. Open the installer again and turn on **Let your colleagues in**. It gives you the address to send them.
2. In Tabularia, create a user for each of them in **Administration → Admin → Users**, and give them
   the folders they need: [Permissions](../governance/permissions.md).

It works as long as your computer is on, awake and on the company's network. The connection is not
encrypted at first: that is fine for the sample data. For confidential data turn on **Encrypted
connection (https)** in the same page. Never open it to the internet.

For more than an afternoon use a Linux server: the
[installer's own guide](https://github.com/JumpAsAService/Tabularia-easy-installer#on-a-linux-server)
says how. For a whole company, use [Kubernetes and Helm](kubernetes.md).

## Save a copy

All your work is inside Docker, on this computer. Open the installer and press **Save a copy** now and
then: everything goes into one file, in the folder `Tabularia-copies`. Keep it on another disk too, and
keep it private: it has your data and the passwords in it.

## Remove everything

1. If you may need your work again, save a copy first.
2. Open the installer and press **Uninstall**, at the bottom of the page. It asks for the name of the
   installation, because it deletes all that you and your colleagues have done, the sample data too.
3. Throw away the installer.

Docker stays, with whatever else you keep in it. If you do not need it, remove it as any other program.

## If something goes wrong

Open the installer again: it goes on from where it stopped, and says what to do. If it is not enough,
the [installer's guide](https://github.com/JumpAsAService/Tabularia-easy-installer#if-something-goes-wrong)
has the usual cases, and you can [open an issue](https://github.com/JumpAsAService/Tabularia/issues/new/choose):
everybody can read it, so leave out passwords and data.
