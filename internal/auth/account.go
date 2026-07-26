package auth

import (
	"net/mail"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tigerclub/tigerclub/internal/apperror"
)

var e164Pattern = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// NormalizeAccount validates and canonicalizes a login identifier.
func NormalizeAccount(accountType AccountType, account string) (string, error) {
	account = strings.TrimSpace(account)
	if account == "" || len(account) > 128 {
		return "", apperror.New(apperror.CodeInvalidArgument, "登录标识格式不正确")
	}

	switch accountType {
	case AccountTypePhone:
		if !e164Pattern.MatchString(account) {
			return "", apperror.New(apperror.CodeInvalidArgument, "手机号必须使用 E.164 格式")
		}
		return account, nil
	case AccountTypeEmail:
		account = strings.ToLower(account)
		if !utf8.ValidString(account) || strings.ContainsAny(account, " \t\r\n") {
			return "", apperror.New(apperror.CodeInvalidArgument, "邮箱格式不正确")
		}
		parsed, err := mail.ParseAddress(account)
		if err != nil || parsed.Address != account || !strings.Contains(account, "@") {
			return "", apperror.New(apperror.CodeInvalidArgument, "邮箱格式不正确")
		}
		return account, nil
	default:
		return "", apperror.New(apperror.CodeInvalidArgument, "account_type 只能是 phone 或 email")
	}
}

// ValidateNickname validates and trims a display nickname.
func ValidateNickname(nickname string) (string, error) {
	nickname = strings.TrimSpace(nickname)
	count := utf8.RuneCountInString(nickname)
	if count < 1 || count > 64 || !utf8.ValidString(nickname) {
		return "", apperror.New(apperror.CodeInvalidArgument, "昵称长度必须为 1 到 64 个字符")
	}
	return nickname, nil
}
