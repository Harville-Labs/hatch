export type Visibility = {
  readonly hidden: boolean;
  addEventListener(type: "visibilitychange", listener: () => void): void;
  removeEventListener(type: "visibilitychange", listener: () => void): void;
};

export function poll(refresh: () => void, every: number, page: Visibility = document): () => void {
  const timer = setInterval(() => {
    if (!page.hidden) refresh();
  }, every);
  const onVisible = () => {
    if (!page.hidden) refresh();
  };
  page.addEventListener("visibilitychange", onVisible);
  return () => {
    clearInterval(timer);
    page.removeEventListener("visibilitychange", onVisible);
  };
}
