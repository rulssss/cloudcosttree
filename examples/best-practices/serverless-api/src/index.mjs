import { randomUUID } from "node:crypto";
import { DynamoDBClient } from "@aws-sdk/client-dynamodb";
import { DynamoDBDocumentClient, GetCommand, PutCommand } from "@aws-sdk/lib-dynamodb";

// Outside the handler, so warm calls reuse it.
const db = DynamoDBDocumentClient.from(new DynamoDBClient({}));
const TableName = process.env.TABLE;

const reply = (statusCode, body) => ({
  statusCode,
  headers: { "content-type": "application/json" },
  body: JSON.stringify(body),
});

export const handler = async (event) => {
  if (event.routeKey === "GET /orders/{id}") {
    const { Item } = await db.send(new GetCommand({ TableName, Key: { id: event.pathParameters.id } }));
    return Item ? reply(200, Item) : reply(404, { error: "not found" });
  }

  let order;
  try {
    const raw = event.isBase64Encoded ? Buffer.from(event.body, "base64").toString() : event.body;
    order = JSON.parse(raw);
  } catch {
    order = null;
  }
  if (order === null || typeof order !== "object" || Array.isArray(order)) {
    return reply(400, { error: "the body must be a JSON object" });
  }
  const Item = { ...order, id: randomUUID() };
  await db.send(new PutCommand({ TableName, Item }));
  return reply(201, Item);
};
