CREATE TABLE IF NOT EXISTS items (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL CHECK (name <> ''),
    description TEXT NOT NULL DEFAULT ''
) STRICT;

CREATE TABLE IF NOT EXISTS loans (
    id          INTEGER PRIMARY KEY,
    item_id     INTEGER NOT NULL REFERENCES items (id),
    borrower    TEXT NOT NULL CHECK (borrower <> ''),
    loaned_on   TEXT NOT NULL,
    due_on      TEXT NOT NULL CHECK (due_on >= loaned_on),
    returned_on TEXT
) STRICT;

-- An item can have many past loans but only one that is still open.
CREATE UNIQUE INDEX IF NOT EXISTS one_pending_loan_per_item
    ON loans (item_id) WHERE returned_on IS NULL;
