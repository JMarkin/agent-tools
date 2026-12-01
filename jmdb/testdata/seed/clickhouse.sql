USE shop;

CREATE TABLE users (
  id UInt32,
  name String,
  email String,
  role LowCardinality(String),
  phone Nullable(String)
) ENGINE = MergeTree ORDER BY id;

CREATE TABLE orders (
  id UInt32,
  user_id UInt32,
  amount Decimal(10, 2),
  status LowCardinality(String),
  created_at DateTime
) ENGINE = MergeTree ORDER BY id;

INSERT INTO users VALUES
  (1, 'Alice', 'alice@co.com', 'admin', '+100'),
  (2, 'Bob', 'bob@co.com', 'user', NULL),
  (3, 'Charlie', 'charlie@co.com', 'user', '+300'),
  (4, 'Dana', 'dana@co.com', 'moderator', NULL);

INSERT INTO orders VALUES
  (1, 1, 10.50, 'delivered', '2024-01-02 10:00:00'),
  (2, 1, 99.99, 'shipped', '2024-01-03 11:00:00'),
  (3, 2, 5.00, 'pending', '2024-01-04 12:00:00'),
  (4, 3, 250.75, 'delivered', '2024-01-05 13:00:00'),
  (5, 3, 12.00, 'cancelled', '2024-01-06 14:00:00');
