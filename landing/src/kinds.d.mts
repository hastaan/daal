// Types for kinds.mjs (plain JavaScript so check-downloads.mjs can run
// with node alone, before any npm install).

export type Platform = 'android' | 'windows' | 'linux';
export type Kind = 'apk-arm64' | 'apk-arm32' | 'win-full' | 'win-small' | 'deb' | 'rpm' | 'appimage';

export interface KindInfo {
  platform: Platform;
  main: boolean;
  name: (version: string) => RegExp;
  example: (version: string) => string;
}

export const KINDS: Record<Kind, KindInfo>;
export const PLATFORM_ORDER: Platform[];
export function kindsOf(platform: Platform): Kind[];
export const WINDOWS_CONNECT_WALKED: string;
export function windowsReady(): boolean;
export const LINUX_PACKAGE_WALKED: string;
export function linuxReady(): boolean;
export const DESKTOP_KINDS: Kind[];
