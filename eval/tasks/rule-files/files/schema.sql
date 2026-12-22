CREATE TABLE sales (
    id INTEGER PRIMARY KEY,
    sold_on TEXT NOT NULL, -- YYYY-MM-DD
    amount_cents INTEGER NOT NULL,
    canceled INTEGER NOT NULL DEFAULT 0 -- 1 when the sale was canceled
);
