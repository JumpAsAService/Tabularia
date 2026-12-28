// The installer's files, attached to every release of its repository (site.config.mjs,
// `installerRepo`) under names that never change, so a link to the latest release stays good.
// docs/deploy/your-computer.md names the same files: tests/downloads.test.ts keeps them together.
import type { OsSystem } from '~/composables/useOsChoice'

export interface InstallerFile { name: string, mb: number }

export const INSTALLER_FILES = {
  windows: { name: 'tabularia-installer-windows.exe', mb: 67 },
  macos: { name: 'tabularia-installer-mac.zip', mb: 41 },
  linux: { name: 'tabularia-installer-linux-amd64.tar.gz', mb: 20 },
  linuxArm: { name: 'tabularia-installer-linux-arm64.tar.gz', mb: 18 },
} satisfies Record<string, InstallerFile>

export const INSTALLER_CHECKSUMS = 'SHA256SUMS'

export const latestFile = (repo: string, name: string) => `${repo}/releases/latest/download/${name}`

/** The systems of the download cards, the visitor's first. */
export function systemsFor (os: OsSystem | null): OsSystem[] {
  const all: OsSystem[] = ['windows', 'macos', 'linux']
  return os ? [os, ...all.filter(s => s !== os)] : all
}
