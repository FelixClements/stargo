import { Toast } from "radix-ui";
import { useSyncExternalStore } from "react";

let message = { text: "", number: 0 };
let changed = () => {};

/** Shows a short message for a few seconds, such as "Saved." Only for good news: an error stays on the page. */
export function say(text: string) {
  message = { text, number: message.number + 1 };
  changed();
}

/** The place for these messages. Screen readers read them out. */
export function Messages() {
  const { text, number } = useSyncExternalStore(
    (onChange) => {
      changed = onChange;
      return () => {};
    },
    () => message,
  );
  return (
    <Toast.Provider duration={5000}>
      {text && (
        <Toast.Root key={number} className="bg-foreground text-background rounded-md px-4 py-3 text-sm shadow-lg data-[state=closed]:hidden">
          <Toast.Title className="wrap-anywhere">{text}</Toast.Title>
        </Toast.Root>
      )}
      <Toast.Viewport className="fixed bottom-4 left-1/2 z-50 w-max max-w-[calc(100%-2rem)] -translate-x-1/2" />
    </Toast.Provider>
  );
}
