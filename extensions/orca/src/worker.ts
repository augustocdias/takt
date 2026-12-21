// Runs Takt for the panel. Orca's frames have no process access, so the page
// asks this worker, which runs only the commands the Herdr panel runs.
import { execFile } from 'node:child_process'
import { homedir } from 'node:os'
import { join } from 'node:path'
import type { OrcaWorkerApi } from 'orca/worker'
import { allowed, allowedTab } from './logic.ts'

// A desktop app can start with a shorter PATH than a terminal has.
const programs = ['takt', '/usr/bin/takt', '/usr/local/bin/takt', '/opt/homebrew/bin/takt', join(homedir(), '.local/bin/takt')]

type Result = { code: number; stdout: string }

function runOne(program: string, args: string[]): Promise<Result | null> {
  return new Promise(resolve => {
    execFile(program, args, { timeout: 30_000, maxBuffer: 16 * 1024 * 1024, killSignal: 'SIGKILL', encoding: 'utf8' }, (error, stdout) => {
      if (error && (error as NodeJS.ErrnoException).code === 'ENOENT') return resolve(null)
      const code = error ? (typeof error.code === 'number' ? error.code : 1) : 0
      resolve({ code, stdout })
    })
  })
}

export async function takt(args: string[], run = runOne): Promise<Result> {
  for (const program of programs) {
    const result = await run(program, args)
    if (result) return result
  }
  return { code: 127, stdout: '' }
}

function refuse(): never {
  throw Object.assign(new Error('Not a command the Takt panel runs.'), { code: 'invalid_params' })
}

export default function activate(orca: OrcaWorkerApi): void {
  orca.panels.handle('takt', async (input: any) => {
    if (!allowed(input?.args)) refuse()
    return takt(input.args)
  })
  // Account sign-in, removal and editing are interactive: they open in a
  // terminal of the focused workspace, as the Herdr panel opens a tab.
  orca.panels.handle('tab', async (input: any) => {
    if (!allowedTab(input?.argv) || typeof input.name !== 'string' || input.name.length > 80) refuse()
    const context: any = await orca.host.call('workspace.readContext', {})
    if (!context?.workspaceId) return { opened: false }
    // Every argument passed allowedTab, so none needs quoting.
    const { terminalId }: any = await orca.host.call('terminal.create', {
      workspaceId: context.workspaceId,
      title: input.name,
      command: input.argv.join(' ')
    })
    if (orca.host.has('terminal.focus')) await orca.host.call('terminal.focus', { terminalId }).catch(() => {})
    return { opened: true }
  })
}
