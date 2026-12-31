/** The settings of a field for a new password. */
export const newPassword = {
  name: "password",
  type: "password",
  autoComplete: "new-password",
  minLength: 12,
  maxLength: 128,
  hint: "At least 12 characters. A few words that only you would put together work well.",
  required: true,
};
