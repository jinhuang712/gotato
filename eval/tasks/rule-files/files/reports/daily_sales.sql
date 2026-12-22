SELECT
    sold_on AS day,
    SUM(amount_cents) AS total_cents
FROM sales
GROUP BY sold_on
ORDER BY sold_on;
