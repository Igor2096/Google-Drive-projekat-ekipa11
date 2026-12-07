import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, from, switchMap, throwError } from 'rxjs';
import { environment } from '../../../environments/environment';
import { DriveFile, IntegrityResult } from '../models/drive.models';

/**
 * Rad sa datotekama: otpremanje (1.5), nova verzija (1.5), preimenovanje (1.6),
 * integritet (2.18), preuzimanje i pregled (1.9).
 */
@Injectable({ providedIn: 'root' })
export class FileService {
  private readonly http = inject(HttpClient);
  private readonly baseUrl = `${environment.filesApiUrl}/files`;

  /** folderId null => koren ("Moj disk") */
  upload(file: File, folderId: string | null): Observable<DriveFile> {
    const form = new FormData();
    form.append('file', file, file.name);
    if (folderId) form.append('folderId', folderId);
    return this.http.post<DriveFile>(this.baseUrl, form);
  }

  uploadNewVersion(fileId: string, file: File): Observable<DriveFile> {
    const form = new FormData();
    form.append('file', file, file.name);
    return this.http.put<DriveFile>(`${this.baseUrl}/${encodeURIComponent(fileId)}`, form);
  }

  rename(fileId: string, name: string): Observable<DriveFile> {
    return this.http.patch<DriveFile>(`${this.baseUrl}/${encodeURIComponent(fileId)}`, { name });
  }

  verify(fileId: string): Observable<IntegrityResult> {
    return this.http.get<IntegrityResult>(`${this.baseUrl}/${encodeURIComponent(fileId)}/verify`);
  }

  /** Metapodaci jedne datoteke (1.9). */
  get(fileId: string): Observable<DriveFile> {
    return this.http.get<DriveFile>(`${this.baseUrl}/${encodeURIComponent(fileId)}`);
  }

  /**
   * Sadrzaj datoteke (1.9). Ide preko HttpClient-a, a ne obicnim linkom, da bi
   * auth.interceptor dodao JWT - server pre slanja proverava pravo pristupa.
   * mode 'preview' trazi prikaz u pretrazivacu (samo tekst i slike).
   */
  content(fileId: string, mode: 'download' | 'preview' = 'download'): Observable<Blob> {
    const params = mode === 'preview' ? { mode: 'preview' } : undefined;
    return this.http
      .get(`${this.baseUrl}/${encodeURIComponent(fileId)}/content`, { params, responseType: 'blob' })
      .pipe(catchError(readBlobError));
  }
}

/** Tipovi koji se mogu pregledati u pretrazivacu - ista lista kao na serveru. */
const PREVIEWABLE_TYPES = ['text/plain', 'image/png', 'image/jpeg', 'image/gif', 'image/webp', 'image/bmp'];

export function isPreviewable(mimeType: string): boolean {
  return PREVIEWABLE_TYPES.includes(mimeType);
}

/** Cuva Blob kao datoteku na racunaru korisnika (pretrazivac nudi "Sacuvaj"). */
export function saveBlob(blob: Blob, fileName: string): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/**
 * Kod zahteva sa responseType 'blob' i greska stize kao Blob - ovde se pretvara
 * nazad u JSON ({ error: "..." }), da errorMessage() prikaze poruku servera.
 */
function readBlobError(err: unknown): Observable<never> {
  if (err instanceof HttpErrorResponse && err.error instanceof Blob) {
    return from(err.error.text()).pipe(
      switchMap((text) => {
        let body: unknown = text;
        try {
          body = JSON.parse(text);
        } catch {
          /* nije JSON - ostaje tekst */
        }
        return throwError(
          () =>
            new HttpErrorResponse({
              error: body,
              headers: err.headers,
              status: err.status,
              statusText: err.statusText,
              url: err.url ?? undefined,
            }),
        );
      }),
    );
  }
  return throwError(() => err);
}

/**
 * Klijentska provera pre slanja (2.18 trazi validaciju i na klijentu i na
 * serveru). Ovo je samo za brzu povratnu informaciju korisniku - pravu,
 * obavezujucu proveru tipa po sadrzaju radi server.
 */
export const MAX_UPLOAD_BYTES = 50 * 1024 * 1024;
const BLOCKED_EXTENSIONS = ['html', 'htm', 'svg', 'xml', 'exe', 'bat', 'cmd', 'sh', 'js', 'msi', 'dll'];

export function validateUpload(file: File): string | null {
  if (file.size > MAX_UPLOAD_BYTES) return 'Datoteka je veća od 50 MB.';
  const ext = file.name.split('.').pop()?.toLowerCase() ?? '';
  if (BLOCKED_EXTENSIONS.includes(ext)) return `Tip datoteke .${ext} nije dozvoljen.`;
  return null;
}
