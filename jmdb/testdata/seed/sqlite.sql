CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'user',
  phone TEXT
);

CREATE UNIQUE INDEX idx_users_email ON users(email);
CREATE INDEX idx_users_role ON users(role);

CREATE TABLE orders (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  amount REAL NOT NULL,
  status TEXT NOT NULL,
  created_at TEXT
);

INSERT INTO users (id, name, email, role, phone) VALUES
  (1, 'Alice', 'alice@co.com', 'admin', '+100'),
  (2, 'Bob', 'bob@co.com', 'user', NULL),
  (3, 'Charlie', 'charlie@co.com', 'user', '+300'),
  (4, 'Dana', 'dana@co.com', 'moderator', NULL);

INSERT INTO orders (id, user_id, amount, status, created_at) VALUES
  (1, 1, 10.50, 'delivered', '2024-01-02 10:00:00'),
  (2, 1, 99.99, 'shipped', '2024-01-03 11:00:00'),
  (3, 2, 5.00, 'pending', '2024-01-04 12:00:00'),
  (4, 3, 250.75, 'delivered', '2024-01-05 13:00:00'),
  (5, 3, 12.00, 'cancelled', '2024-01-06 14:00:00');
