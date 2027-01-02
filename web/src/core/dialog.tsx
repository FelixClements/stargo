import { type ComponentProps, type ReactNode, useId, useLayoutEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";

/**
 * A window over the page, for as long as it is there. The browser itself keeps the keyboard inside,
 * closes it with Escape, and goes back to the button that opened it. @public
 */
export function Dialog({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const opened = dialog.current;
    opened?.showModal();
    return () => opened?.close();
  }, []);
  return (
    <dialog
      ref={dialog}
      aria-labelledby={id}
      // Escape. The window closes because the page takes it away, so the two never disagree.
      onCancel={(event) => {
        if (event.target === dialog.current) {
          event.preventDefault();
          onClose();
        }
      }}
      // A browser can also close it by itself.
      onClose={() => dialog.current?.open === false && onClose()}
      className="bg-card text-card-foreground m-auto w-[calc(100%-2rem)] max-w-lg space-y-4 rounded-xl text-left text-base font-normal border p-6 shadow-lg backdrop:bg-black/50"
    >
      <h2 id={id} className="text-lg font-semibold wrap-anywhere">
        {title}
      </h2>
      {children}
    </dialog>
  );
}

/** A button that first asks whether somebody is sure. */
export function ConfirmButton(props: { question: string; explanation?: string; act: () => void } & Omit<ComponentProps<typeof Button>, "onClick">) {
  const { question, explanation, act, ...button } = props;
  const [asking, setAsking] = useState(false);
  const acted = useRef(false); // the window closes only when React draws the page again, and two fast clicks are faster
  return (
    <>
      <Button
        variant="outline"
        {...button}
        onClick={() => {
          acted.current = false;
          setAsking(true);
        }}
      />
      {asking && (
        <Dialog title={question} onClose={() => setAsking(false)}>
          {explanation && <p className="wrap-anywhere">{explanation}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="outline" onClick={() => setAsking(false)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                setAsking(false);
                if (!acted.current) {
                  acted.current = true;
                  act();
                }
              }}
            >
              {button.children}
            </Button>
          </div>
        </Dialog>
      )}
    </>
  );
}
