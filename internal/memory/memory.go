// Package memory persists lightweight agent state in DynamoDB.
package memory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const userPK = "USER#me"

type Store struct {
	db    *dynamodb.Client
	table string
}

func New(cfg aws.Config, table string) *Store {
	return &Store{db: dynamodb.NewFromConfig(cfg), table: table}
}

// Preferences is free-form user context injected into prompts.
type Preferences struct {
	PK    string `dynamodbav:"pk"`
	SK    string `dynamodbav:"sk"`
	Notes string `dynamodbav:"notes"`
}

// DayExpenses is one evening run's result, kept for weekly trends.
type DayExpenses struct {
	PK         string             `dynamodbav:"pk"`
	SK         string             `dynamodbav:"sk"`
	Date       string             `dynamodbav:"date"`
	Total      float64            `dynamodbav:"total"`
	Currency   string             `dynamodbav:"currency"`
	ByCategory map[string]float64 `dynamodbav:"by_category"`
}

func expenseSK(date string) string { return "EXPENSE#" + date }

func (s *Store) Preferences(ctx context.Context) (string, error) {
	res, err := s.db.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.table),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: userPK},
			"sk": &types.AttributeValueMemberS{Value: "PREFS"},
		},
	})
	if err != nil {
		return "", fmt.Errorf("get preferences: %w", err)
	}
	if res.Item == nil {
		return "", nil
	}
	var p Preferences
	if err := attributevalue.UnmarshalMap(res.Item, &p); err != nil {
		return "", fmt.Errorf("decode preferences: %w", err)
	}
	return p.Notes, nil
}

func (s *Store) PutDayExpenses(ctx context.Context, d DayExpenses) error {
	d.PK, d.SK = userPK, expenseSK(d.Date)
	item, err := attributevalue.MarshalMap(d)
	if err != nil {
		return fmt.Errorf("encode day expenses: %w", err)
	}
	if _, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(s.table), Item: item}); err != nil {
		return fmt.Errorf("put day expenses: %w", err)
	}
	return nil
}

// MarkUpdateProcessed records a Telegram update id and reports whether it was
// new. Telegram retries webhook deliveries; the conditional put makes
// processing idempotent. Items expire via the table's TTL after a day.
func (s *Store) MarkUpdateProcessed(ctx context.Context, updateID int64) (bool, error) {
	_, err := s.db.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.table),
		Item: map[string]types.AttributeValue{
			"pk":         &types.AttributeValueMemberS{Value: userPK},
			"sk":         &types.AttributeValueMemberS{Value: fmt.Sprintf("UPDATE#%d", updateID)},
			"expires_at": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", time.Now().Add(24*time.Hour).Unix())},
		},
		ConditionExpression: aws.String("attribute_not_exists(sk)"),
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return false, nil
		}
		return false, fmt.Errorf("mark update processed: %w", err)
	}
	return true, nil
}

// RecentExpenses returns up to the last 7 daily records ending at endDate.
func (s *Store) RecentExpenses(ctx context.Context, endDate time.Time) ([]DayExpenses, error) {
	from := endDate.AddDate(0, 0, -6).Format("2006-01-02")
	to := endDate.Format("2006-01-02")
	res, err := s.db.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(s.table),
		KeyConditionExpression: aws.String("pk = :pk AND sk BETWEEN :from AND :to"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk":   &types.AttributeValueMemberS{Value: userPK},
			":from": &types.AttributeValueMemberS{Value: expenseSK(from)},
			":to":   &types.AttributeValueMemberS{Value: expenseSK(to)},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("query recent expenses: %w", err)
	}
	var out []DayExpenses
	if err := attributevalue.UnmarshalListOfMaps(res.Items, &out); err != nil {
		return nil, fmt.Errorf("decode recent expenses: %w", err)
	}
	return out, nil
}
