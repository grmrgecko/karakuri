package notification

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/arn"
	sms "github.com/aws/aws-sdk-go-v2/service/pinpointsmsvoicev2"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

var (
	awsReceiveConsumers sync.Map
	snsCertPath         = regexp.MustCompile(`^/SimpleNotificationService-[0-9a-fA-F]+\.pem$`)
	awsAccount          = regexp.MustCompile(`^[0-9]{12}$`)
)

// snsDelivery is the signed SNS notification sent to the configured queue.
type snsDelivery struct {
	Type             string  `json:"Type"`
	TopicARN         string  `json:"TopicArn"`
	ID               string  `json:"MessageId"`
	Message          string  `json:"Message"`
	Subject          *string `json:"Subject"`
	Timestamp        string  `json:"Timestamp"`
	Signature        string  `json:"Signature"`
	SignatureVersion string  `json:"SignatureVersion"`
	CertificateURL   string  `json:"SigningCertURL"`
}

// awsReceiveRoute binds the HTTPS queue URL to the configured regional topic account.
func awsReceiveRoute(credentials map[string]string) bool {
	topic, err := arn.Parse(credentials["receive_topic_arn"])
	if err != nil || topic.Partition != "aws" || topic.Service != "sns" ||
		topic.Region != credentials["region"] || topic.Region == "" || !chatServiceID.MatchString(topic.Region) ||
		!awsAccount.MatchString(topic.AccountID) || !chatServiceID.MatchString(topic.Resource) {
		return false
	}
	queue, err := url.Parse(credentials["receive_queue_url"])
	if err != nil || queue.Scheme != "https" || queue.Host != "sqs."+topic.Region+".amazonaws.com" ||
		queue.User != nil || queue.RawQuery != "" || queue.ForceQuery || queue.Fragment != "" || queue.EscapedPath() != queue.Path {
		return false
	}
	prefix := "/" + topic.AccountID + "/"
	name, ok := strings.CutPrefix(queue.Path, prefix)
	return ok && chatServiceID.MatchString(name)
}

// receiveAWSQueue consumes an explicitly dedicated SQS subscription using AWS authorization.
func (d *Driver) receiveAWSQueue(ctx context.Context) {
	queue := d.cfg.Credentials["receive_queue_url"]
	for {
		if _, taken := awsReceiveConsumers.LoadOrStore(queue, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving from this AWS queue")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	defer awsReceiveConsumers.CompareAndDelete(queue, d)

	hc := privateClient(ctx)
	client := sqs.NewFromConfig(notificationAWSConfig(d.cfg.Credentials, hc))
	certs := map[string]*x509.Certificate{}
	for ctx.Err() == nil {
		result, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: aws.String(queue),
			MaxNumberOfMessages: 10, WaitTimeSeconds: 10, VisibilityTimeout: 90})
		if err != nil {
			d.receiveStatus(ctx, integrations.StateError, "Could not receive from the AWS queue")
			if !waitNotification(ctx, 5*time.Second) {
				return
			}
			continue
		}
		d.receiveStatus(ctx, integrations.StateConnected, "")
		for _, message := range result.Messages {
			if ctx.Err() != nil {
				return
			}
			msgCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			err = d.processSNSDelivery(msgCtx, hc, certs, aws.ToString(message.Body))
			cancel()
			if err == nil || errors.Is(err, errCallbackSignature) || errors.Is(err, errCallbackPayload) {
				_, err = client.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: aws.String(queue), ReceiptHandle: message.ReceiptHandle})
			}
			if err != nil {
				d.receiveStatus(ctx, integrations.StateError, "Could not verify or acknowledge the AWS message")
			}
		}
	}
}

// processSNSDelivery checks the topic ARN and payload signature before admitting a delivery.
func (d *Driver) processSNSDelivery(ctx context.Context, hc *http.Client, certs map[string]*x509.Certificate, body string) error {
	var delivery snsDelivery
	if json.Unmarshal([]byte(body), &delivery) != nil || delivery.Type != "Notification" || delivery.Message == "" {
		return errCallbackPayload
	}
	if delivery.TopicARN != d.cfg.Credentials["receive_topic_arn"] ||
		delivery.SignatureVersion != "2" || !chatServiceID.MatchString(delivery.ID) {
		return errCallbackSignature
	}
	sentAt, err := time.Parse(time.RFC3339Nano, delivery.Timestamp)
	if err != nil || sentAt.After(time.Now().Add(time.Minute)) || sentAt.Before(time.Now().Add(-24*time.Hour)) {
		return errCallbackSignature
	}
	if err := verifySNSDelivery(ctx, hc, certs, d.cfg.Credentials["region"], delivery); err != nil {
		return err
	}
	switch d.cfg.Service {
	case "amazonsns":
		return d.dispatchAWSSMS(ctx, delivery.Message, sentAt)
	case "amazonses":
		return d.dispatchSESEmail(ctx, delivery.Message)
	}
	return errCallbackPayload
}

// verifySNSDelivery accepts keys only from the expected regional AWS certificate endpoint.
func verifySNSDelivery(ctx context.Context, hc *http.Client, certs map[string]*x509.Certificate, region string, delivery snsDelivery) error {
	address, err := url.Parse(delivery.CertificateURL)
	if err != nil || address.Scheme != "https" || address.Host != "sns."+region+".amazonaws.com" ||
		address.User != nil || address.RawQuery != "" || address.ForceQuery || address.Fragment != "" ||
		!snsCertPath.MatchString(address.EscapedPath()) {
		return errCallbackSignature
	}
	signature, err := base64.StdEncoding.DecodeString(delivery.Signature)
	if err != nil || len(signature) < 128 || len(signature) > 1024 {
		return errCallbackSignature
	}
	cert := certs[delivery.CertificateURL]
	if cert == nil || time.Now().After(cert.NotAfter) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, delivery.CertificateURL, nil)
		if err != nil {
			return errCallbackSignature
		}
		res, err := hc.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("SNS signing certificate request failed")
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 16384))
		if err != nil {
			return err
		}
		block, _ := pem.Decode(raw)
		if block == nil || block.Type != "CERTIFICATE" {
			return fmt.Errorf("SNS returned no signing certificate")
		}
		cert, err = x509.ParseCertificate(block.Bytes)
		if err != nil {
			return fmt.Errorf("SNS returned an invalid signing certificate")
		}
		if len(certs) >= 8 {
			clear(certs)
		}
		certs[delivery.CertificateURL] = cert
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) {
		return errCallbackSignature
	}
	digest := sha256.Sum256([]byte(delivery.signedSNSContent()))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return errCallbackSignature
	}
	return nil
}

// signedSNSContent writes Notification fields in AWS's documented canonical order.
func (delivery snsDelivery) signedSNSContent() string {
	out := "Message\n" + delivery.Message + "\nMessageId\n" + delivery.ID + "\n"
	if delivery.Subject != nil {
		out += "Subject\n" + *delivery.Subject + "\n"
	}
	return out + "Timestamp\n" + delivery.Timestamp + "\nTopicArn\n" + delivery.TopicARN + "\nType\n" + delivery.Type + "\n"
}

// dispatchAWSSMS checks the saved AWS number and approved sender before admitting SMS.
func (d *Driver) dispatchAWSSMS(ctx context.Context, content string, sentAt time.Time) error {
	var message struct {
		From string `json:"originationNumber"`
		To   string `json:"destinationNumber"`
		Body string `json:"messageBody"`
		ID   string `json:"inboundMessageId"`
	}
	if json.Unmarshal([]byte(content), &message) != nil {
		return errCallbackPayload
	}
	source, sender := d.cfg.Credentials["source"], internationalSMSNumber(message.From)
	if message.To != source || sender == "" || source == sender || !chatServiceID.MatchString(message.ID) || message.Body == "" {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != sender {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return sendAWSSMS(ctx, privateClient(ctx), d.cfg.Credentials, sender, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: message.Body, Provider: "amazonsns",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: message.ID, SentAt: sentAt.UTC(), ConversationType: "sms"},
			origin, source+":"+message.ID)
	}
	return nil
}

// sendAWSSMS uses the explicit AWS origination number for the approved destination.
func sendAWSSMS(ctx context.Context, hc *http.Client, credentials map[string]string, recipient, text string) error {
	client := sms.NewFromConfig(notificationAWSConfig(credentials, hc))
	result, err := client.SendTextMessage(ctx, &sms.SendTextMessageInput{OriginationIdentity: aws.String(credentials["source"]),
		DestinationPhoneNumber: aws.String(recipient), MessageBody: aws.String(text), MessageType: "TRANSACTIONAL"})
	if err != nil {
		return err
	}
	if result == nil || aws.ToString(result.MessageId) == "" {
		return fmt.Errorf("AWS did not accept the text message")
	}
	return nil
}
