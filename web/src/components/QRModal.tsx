import { Copy, Download, ExternalLink } from 'lucide-react';
import { toast } from 'sonner';
import { api, type LinkItem } from '../lib/api';
import { Button } from './ui/button';
import { Dialog } from './ui/dialog';

interface QRModalProps {
  link: LinkItem | null;
  onClose: () => void;
}

export function QRModal({ link, onClose }: QRModalProps) {
  if (!link) return null;

  const qrSrc = api.qrURL(link.code);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(link.short_url);
      toast.success('Short URL copied to clipboard');
    } catch {
      toast.error('Unable to copy to clipboard');
    }
  };

  return (
    <Dialog
      open={Boolean(link)}
      onClose={onClose}
      title={`QR Code · /${link.code}`}
      description={link.title || link.original_url}
      className="max-w-sm"
    >
      <div className="flex flex-col items-center gap-4">
        <div className="rounded-xl border border-border bg-white p-4 shadow-xs">
          <img
            src={qrSrc}
            alt={`QR code for ${link.short_url}`}
            className="h-52 w-52"
            data-testid="qr-modal-image"
          />
        </div>

        <div className="w-full rounded-lg border border-border bg-muted px-3 py-2 text-center font-mono text-xs text-foreground break-all">
          {link.short_url}
        </div>

        <div className="flex w-full items-center gap-2">
          <Button variant="outline" className="flex-1" onClick={handleCopy}>
            <Copy className="h-4 w-4" />
            Copy URL
          </Button>
          <a
            href={qrSrc}
            download={`qr-${link.code}.svg`}
            className="inline-flex h-10 flex-1 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-medium text-primary-foreground hover:opacity-90"
          >
            <Download className="h-4 w-4" />
            SVG
          </a>
          <a
            href={link.short_url}
            target="_blank"
            rel="noreferrer"
            title="Open short URL"
            className="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-card text-foreground hover:bg-muted"
          >
            <ExternalLink className="h-4 w-4" />
          </a>
        </div>
      </div>
    </Dialog>
  );
}
